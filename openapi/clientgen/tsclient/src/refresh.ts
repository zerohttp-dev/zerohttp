/** Coordinates a session refresh across tabs or other execution contexts. */
export interface RefreshCoordinator {
  /**
   * Runs one refresh. When since is set, the coordinator may skip the call
   * when another context already refreshed after that time. Scope identifies
   * the refresh endpoint, so independent clients can keep separate markers.
   */
  run(
    refresh: () => Promise<void>,
    since?: number,
    scope?: string,
  ): Promise<void>
  /**
   * Reports whether another context completed a refresh within the grace
   * window. Used when the refresh token was already consumed by another tab.
   */
  recentlyRefreshed?(scope?: string): boolean
}

/** Configuration for transparent session refresh. */
export interface RefreshConfig {
  /** Endpoint that rotates the session. */
  path: string
  /**
   * Path prefixes that never trigger a refresh. The refresh path is always
   * excluded.
   */
  authPaths?: readonly string[]
  /** Optional cross-tab coordination. */
  coordinator?: RefreshCoordinator
}

/** Options for the browser refresh coordinator. */
export interface BrowserRefreshCoordinatorOptions {
  /** Web Locks name. Default: `zerohttp:refresh:<scope>`. */
  lockName?: string
  /**
   * localStorage key holding the last successful refresh time.
   * Default: `zerohttp:last-refresh:<scope>`.
   */
  storageKey?: string
  /** How long a successful refresh counts as recent. Default: 10 seconds. */
  graceMs?: number
  /**
   * How long to wait for another tab's refresh lock. Default: 30 seconds;
   * zero waits indefinitely.
   */
  lockTimeoutMs?: number
}

const defaultRefreshLock = "zerohttp:refresh"
const defaultRefreshStorage = "zerohttp:last-refresh"
const defaultRefreshGraceMs = 10_000
const defaultLockTimeoutMs = 30_000
const maxFutureSkewMs = 5_000

type RefreshRequestSender = () => Promise<void>

/** Validates session refresh configuration. */
export function validateRefreshConfig(config: RefreshConfig): void {
  if (!config.path) {
    throw new Error("client: refresh path is required")
  }
  if (!config.path.startsWith("/")) {
    throw new Error(
      `client: refresh path ${JSON.stringify(config.path)} must start with /`,
    )
  }
  for (const prefix of [...(config.authPaths ?? []), config.path]) {
    if (!prefix.startsWith("/")) {
      throw new Error(
        `client: auth path ${JSON.stringify(prefix)} must start with /`,
      )
    }
  }
}

/** Tracks refresh generations and serializes refresh requests. */
export class RefreshManager {
  readonly path: string
  private readonly authPaths: readonly string[]
  private readonly coordinator?: RefreshCoordinator | undefined
  private readonly scope: string
  private generation = 0
  private refreshing: Promise<void> | null = null

  constructor(config: RefreshConfig, sessionOrigin = "") {
    validateRefreshConfig(config)

    this.path = config.path
    this.authPaths = [...(config.authPaths ?? []), config.path].map(
      normalizePrefix,
    )
    this.coordinator = config.coordinator
    this.scope =
      sessionOrigin === ""
        ? config.path
        : `${sessionOrigin}${config.path}`
  }

  /** Returns the current successful-refresh generation. */
  revision(): number {
    return this.generation
  }

  /** Reports whether path is excluded from session refresh. */
  isAuthPath(path: string): boolean {
    const normalized = normalizePath(path)
    return this.authPaths.some(
      (prefix) =>
        prefix === "/" ||
        normalized === prefix ||
        normalized.startsWith(`${prefix}/`),
    )
  }

  /** Reports whether another context refreshed within the coordinator grace. */
  recentlyRefreshed(): boolean {
    return this.coordinator?.recentlyRefreshed?.(this.scope) ?? false
  }

  /** Records a refresh completed outside this manager, such as another tab. */
  markRefreshed(): void {
    this.generation++
  }

  /**
   * Refreshes the session unless a successful refresh already happened since
   * the caller's request was sent. Concurrent callers share one request.
   * force ignores the generation check.
   */
  async refresh(
    since: number,
    force: boolean,
    send: RefreshRequestSender,
    sentAt: number = Date.now(),
  ): Promise<void> {
    for (;;) {
      if (!force && this.generation > since) {
        return
      }
      if (this.refreshing !== null) {
        await this.refreshing
        continue
      }

      const promise = this.runRefresh(force, send, sentAt)
      this.refreshing = promise
      try {
        await promise
      } finally {
        if (this.refreshing === promise) {
          this.refreshing = null
        }
      }
      return
    }
  }

  private async runRefresh(
    force: boolean,
    send: RefreshRequestSender,
    sentAt: number,
  ): Promise<void> {
    if (this.coordinator !== undefined) {
      await this.coordinator.run(
        send,
        force ? undefined : sentAt,
        this.scope,
      )
    } else {
      await send()
    }
    this.generation++
  }
}

/**
 * Returns a refresh coordinator that serializes refreshes across browser tabs
 * with Web Locks and records the last successful refresh in localStorage.
 */
export function browserRefreshCoordinator(
  options: BrowserRefreshCoordinatorOptions = {},
): RefreshCoordinator {
  const graceMs = options.graceMs ?? defaultRefreshGraceMs
  const lockTimeoutMs = options.lockTimeoutMs ?? defaultLockTimeoutMs
  if (!Number.isFinite(lockTimeoutMs) || lockTimeoutMs < 0) {
    throw new Error(
      "client: refresh lock timeout must be a non-negative finite number",
    )
  }

  return {
    async run(refresh, since, scope) {
      const storageKey =
        options.storageKey ?? scopedName(defaultRefreshStorage, scope)
      const lockName =
        options.lockName ?? scopedName(defaultRefreshLock, scope)
      const execute = async (): Promise<void> => {
        if (since !== undefined && lastRefresh(storageKey) > since) {
          return
        }
        await refresh()
        markRefresh(storageKey, Date.now())
      }

      if (
        typeof navigator !== "undefined" &&
        navigator.locks !== undefined
      ) {
        if (lockTimeoutMs === 0) {
          await navigator.locks.request(lockName, { mode: "exclusive" }, execute)
          return
        }
        const controller = new AbortController()
        let timedOut = false
        const timer = setTimeout(() => {
          timedOut = true
          controller.abort()
        }, lockTimeoutMs)
        try {
          await navigator.locks.request(
            lockName,
            { mode: "exclusive", signal: controller.signal },
            async () => {
              // The lock is held now. A slow refresh is not a lock timeout,
              // and its error must reach the caller unchanged.
              clearTimeout(timer)
              return execute()
            },
          )
        } catch (error) {
          if (timedOut) {
            throw new Error(
              "client: timed out waiting for the session refresh lock",
            )
          }
          throw error
        } finally {
          clearTimeout(timer)
        }
        return
      }
      await execute()
    },

    recentlyRefreshed(scope) {
      const storageKey =
        options.storageKey ?? scopedName(defaultRefreshStorage, scope)
      const at = lastRefresh(storageKey)
      return at > 0 && Date.now() - at < graceMs
    },
  }
}

function scopedName(name: string, scope: string | undefined): string {
  return scope === undefined || scope === "" ? name : `${name}:${scope}`
}

function normalizePrefix(prefix: string): string {
  return prefix === "/" ? prefix : normalizePath(prefix)
}

function normalizePath(path: string): string {
  return path.length > 1 && path.endsWith("/") ? path.slice(0, -1) : path
}

function storage(): Storage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage
  } catch {
    return undefined
  }
}

function lastRefresh(key: string): number {
  try {
    const value = Number(storage()?.getItem(key) ?? "0")
    if (
      !Number.isFinite(value) ||
      value <= 0 ||
      value > Date.now() + maxFutureSkewMs
    ) {
      return 0
    }
    return value
  } catch {
    return 0
  }
}

function markRefresh(key: string, at: number): void {
  try {
    storage()?.setItem(key, String(at))
  } catch {
    // Storage can be unavailable; the lock still serializes tabs.
  }
}
