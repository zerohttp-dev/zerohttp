package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/requestlogger"
)

var apiKeyToTenant = map[string]string{
	"sk-1234567890abcdef": "tenant-acme",
	"sk-abcdef1234567890": "tenant-cyberdyne",
}

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zh.Server {
	return newAppWithLogger(nil)
}

func newAppWithLogger(logger *slog.Logger) *zh.Server {
	app := zh.New(zh.Config{
		Logger: logger,
		RequestLogger: requestlogger.Config{
			LogRequestBody:  true,
			LogResponseBody: true,
			MaxBodySize:     new(1024),
			Fields: []requestlogger.LogField{
				requestlogger.FieldMethod,
				requestlogger.FieldPath,
				requestlogger.FieldStatus,
				requestlogger.FieldDurationHuman,
				requestlogger.FieldRequestBody,
				requestlogger.FieldResponseBody,
			},
			CustomFields: func(r *http.Request) []any {
				var fields []any

				if apiKey := r.Header.Get("X-API-Key"); apiKey != "" {
					if tenantID, ok := apiKeyToTenant[apiKey]; ok {
						fields = append(fields, "tenant_id", tenantID)
					}
				}

				if strings.HasPrefix(r.URL.Path, "/admin/") {
					fields = append(fields, "access_level", "admin")
				}

				return fields
			},
		},
	})

	app.POST("/api/login", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"status":  "success",
			"message": "Login successful",
			"token":   "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
		})
	}))

	app.GET("/admin/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"users": []string{"user1", "user2", "user3"},
		})
	}))

	app.GET("/health", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"status": "healthy",
		})
	}))

	return app
}
