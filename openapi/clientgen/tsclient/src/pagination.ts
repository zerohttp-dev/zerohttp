/** Pagination response header names written by the zerohttp pagination package. */
export const paginationHeaderNames = {
  total: "X-Total",
  totalPages: "X-Total-Pages",
  page: "X-Page",
  perPage: "X-Per-Page",
  prevPage: "X-Prev-Page",
  nextPage: "X-Next-Page",
} as const

/** Reports a response without valid pagination headers. */
export class PaginationError extends Error {
  constructor(message: string) {
    super(message)
    this.name = "PaginationError"
  }
}

/** Describes the pagination state of a response. */
export class PaginationInfo {
  readonly total: number
  readonly totalPages: number
  readonly page: number
  readonly perPage: number
  readonly prevPage?: number | undefined
  readonly nextPage?: number | undefined

  constructor(
    total: number,
    totalPages: number,
    page: number,
    perPage: number,
    prevPage: number | undefined,
    nextPage: number | undefined,
  ) {
    this.total = total
    this.totalPages = totalPages
    this.page = page
    this.perPage = perPage
    this.prevPage = prevPage
    this.nextPage = nextPage
  }

  /** Reports whether a previous page advances before the current page. */
  get hasPrev(): boolean {
    return this.prevPage !== undefined && this.prevPage < this.page
  }

  /** Reports whether next() returns a page. */
  get hasNext(): boolean {
    return this.next() !== undefined
  }

  /**
   * Returns the page number to request next, or undefined when the response
   * does not advertise a next page that advances beyond the current page.
   */
  next(): number | undefined {
    if (this.nextPage === undefined || this.nextPage <= this.page) {
      return undefined
    }
    if (this.totalPages > 0 && this.nextPage > this.totalPages) {
      return undefined
    }
    return this.nextPage
  }
}

/**
 * Parses the core pagination headers. Optional previous and next page headers
 * fill the page numbers; when absent they are derived from page and
 * totalPages.
 */
export function paginationFromHeaders(headers: Headers): PaginationInfo {
  const total = requiredInteger(headers, paginationHeaderNames.total)
  const totalPages = requiredInteger(headers, paginationHeaderNames.totalPages)
  const page = requiredInteger(headers, paginationHeaderNames.page)
  const perPage = requiredInteger(headers, paginationHeaderNames.perPage)

  let prevPage: number | undefined
  const rawPrev = headers.get(paginationHeaderNames.prevPage)
  if (rawPrev !== null && rawPrev !== "") {
    prevPage = parseInteger(paginationHeaderNames.prevPage, rawPrev)
  } else if (page > 1) {
    prevPage = page - 1
  }

  let nextPage: number | undefined
  const rawNext = headers.get(paginationHeaderNames.nextPage)
  if (rawNext !== null && rawNext !== "") {
    nextPage = parseInteger(paginationHeaderNames.nextPage, rawNext)
  } else if (page < totalPages) {
    nextPage = page + 1
  }

  return new PaginationInfo(total, totalPages, page, perPage, prevPage, nextPage)
}

/** Reports a page collection failure while retaining already read items. */
export class CollectPagesError<T> extends Error {
  override readonly cause: unknown
  readonly items: readonly T[]

  constructor(cause: unknown, items: readonly T[]) {
    super("pagination: collecting pages failed")
    this.name = "CollectPagesError"
    this.cause = cause
    this.items = items
  }
}

/** Reads every page from an async page iterator and appends its items. */
export async function collectPages<T>(
  pages: AsyncIterable<readonly T[]>,
): Promise<T[]> {
  const items: T[] = []
  try {
    for await (const page of pages) {
      items.push(...page)
    }
  } catch (error) {
    throw new CollectPagesError(error, items)
  }
  return items
}

function requiredInteger(headers: Headers, name: string): number {
  const value = headers.get(name)
  if (value === null || value === "") {
    throw new PaginationError(
      `pagination: response does not carry pagination headers: missing ${name}`,
    )
  }
  return parseInteger(name, value)
}

function parseInteger(name: string, value: string): number {
  if (!/^[+-]?\d+$/.test(value.trim())) {
    throw new PaginationError(`pagination: invalid ${name} header ${JSON.stringify(value)}`)
  }
  return Number.parseInt(value, 10)
}
