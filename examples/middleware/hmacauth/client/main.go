package main

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
)

const (
	accessKeyID = "service-a"
	secretKey   = "super-secret-key-at-least-32-bytes-long!!"
)

type response struct {
	label  string
	status int
	body   string
	err    error
}

func main() {
	for i, result := range run("http://localhost:8080") {
		if i > 0 {
			fmt.Println()
		}
		fmt.Printf("%d. %s:\n", i+1, result.label)
		if result.err != nil {
			fmt.Printf("  Error: %v\n", result.err)
			continue
		}
		fmt.Printf("  Status: %d\n  Response: %s\n", result.status, result.body)
	}
}

func run(baseURL string) []response {
	signer := hmacauth.NewSigner(accessKeyID, secretKey)

	results := []response{
		request(baseURL+"/api/data", "Request WITHOUT authentication", nil),
		request(baseURL+"/api/data", "Request WITH authentication", signer),
	}

	req, err := http.NewRequest(http.MethodGet, baseURL+"/api/download", nil)
	if err != nil {
		return append(results, response{label: "Presigned URL request", err: err})
	}
	presignedURL, err := signer.PresignURL(req, 5*time.Minute)
	if err != nil {
		return append(results, response{label: "Presigned URL request", err: err})
	}

	return append(results, presignedRequest(presignedURL, "Presigned URL request"))
}

func request(rawURL, label string, signer *hmacauth.Signer) response {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return response{label: label, err: err}
	}
	if signer != nil {
		if err := signer.SignRequest(req); err != nil {
			return response{label: label, err: err}
		}
	}
	return send(req, label)
}

func presignedRequest(presignedURL, label string) response {
	req, err := http.NewRequest(http.MethodGet, presignedURL, nil)
	if err != nil {
		return response{label: label, err: err}
	}
	return send(req, label)
}

func send(req *http.Request, label string) response {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return response{label: label, err: err}
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{label: label, status: resp.StatusCode, err: err}
	}
	return response{label: label, status: resp.StatusCode, body: string(body)}
}
