# Response Rendering Example

Demonstrates all response rendering methods in zerohttp.

## Running

```bash
go run .
```

## Endpoints

- `GET /json` - JSON response with structured data
- `GET /text` - Plain text response
- `GET /html` - HTML response
- `GET /blob` - Binary data (simulated PNG)
- `GET /stream` - Streaming response
- `GET /file` - File download
- `GET /error` - RFC 9457 Problem Detail response

## Available Renderers

| Method                      | Description     | Content-Type               |
|-----------------------------|-----------------|----------------------------|
| `zh.Render.JSON()`          | JSON encoding   | `application/json`         |
| `zh.Render.Text()`          | Plain text      | `text/plain`               |
| `zh.Render.HTML()`          | HTML content    | `text/html`                |
| `zh.Render.Blob()`          | Binary data     | Specified                  |
| `zh.Render.Stream()`        | Streaming I/O   | Specified                  |
| `zh.Render.File()`          | File serving    | Auto-detected              |
| `zh.Render.ProblemDetail()` | RFC 9457 errors | `application/problem+json` |

Use `zh.Render`.
