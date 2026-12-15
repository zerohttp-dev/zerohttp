package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/jwtauth"
)

func main() {
	secret := []byte(os.Getenv("JWT_SECRET"))
	if len(secret) < 32 {
		log.Fatal("JWT_SECRET must be set to a random value of at least 32 bytes")
	}

	log.Fatal(newApp(secret).Start(context.Background()))
}

func newApp(secret []byte) *zh.Server {
	app := zh.New()

	// Simple HS256 token store (no refresh tokens, just access tokens)
	hp := jwtauth.HS256Config{
		Issuer: "zerohttp-example",
	}

	jwtCfg := jwtauth.Config{
		Store:          jwtauth.NewHS256Store(secret, hp),
		RequiredClaims: []string{"sub"},
		ExcludedPaths:  []string{"/login", "/register"},
		// Long expiry - 30 days (or use 0 for no expiry)
		AccessTokenTTL: 30 * 24 * time.Hour,
	}

	// Authenticate all routes; ExcludedPaths keeps the public endpoints
	// open without authentication.
	app.Use(jwtauth.New(jwtCfg))

	// Public endpoints (no auth required)
	app.POST("/login", loginHandler(jwtCfg))
	app.POST("/register", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"message": "registration endpoint - implement your logic here",
		})
	}))

	app.GET("/api/profile", zh.HandlerFunc(profileHandler))
	app.GET("/api/admin", zh.HandlerFunc(adminHandler))

	return app
}

// loginHandler authenticates users and returns a JWT token
func loginHandler(cfg jwtauth.Config) zh.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}

		if err := zh.Bind.JSON(r.Body, &req); err != nil {
			return zh.Render.JSON(w, http.StatusBadRequest, zh.M{"error": "invalid request"})
		}

		// In production, verify against database
		if req.Username != "alice" || req.Password != "secret" {
			return zh.Render.JSON(w, http.StatusUnauthorized, zh.M{"error": "invalid credentials"})
		}

		// Create claims
		claims := jwtauth.HS256Claims{
			"sub":   req.Username,
			"scope": "read write",
		}

		// Generate token
		token, err := jwtauth.GenerateAccessToken(r, claims, cfg)
		if err != nil {
			return zh.Render.JSON(w, http.StatusInternalServerError, zh.M{"error": "failed to generate token"})
		}

		return zh.Render.JSON(w, http.StatusOK, zh.M{
			"access_token": token,
			"token_type":   "Bearer",
			"expires_in":   int(cfg.AccessTokenTTL.Seconds()),
		})
	}
}

func profileHandler(w http.ResponseWriter, r *http.Request) error {
	jwt := jwtauth.GetClaims(r)

	return zh.Render.JSON(w, http.StatusOK, zh.M{
		"subject": jwt.Subject(),
		"scopes":  jwt.Scopes(),
		"message": "This is your profile",
	})
}

func adminHandler(w http.ResponseWriter, r *http.Request) error {
	// Check for admin scope
	if !jwtauth.GetClaims(r).HasScope("admin") {
		return zh.Render.JSON(w, http.StatusForbidden, zh.M{"error": "admin scope required"})
	}

	return zh.Render.JSON(w, http.StatusOK, zh.M{
		"message": "Admin access granted",
	})
}
