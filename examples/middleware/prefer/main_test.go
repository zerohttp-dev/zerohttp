package main

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestItemsWithoutPreferences(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/items").Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("wait_seconds", 0).
		JSONPathEqual("handling", "").
		HeaderNotExists(httpx.HeaderPreferenceApplied)
}

func TestItemsWithPreferences(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/items").
		WithHeader(httpx.HeaderPrefer, "wait=5, return=representation, handling=lenient").
		Build())
	zhtest.AssertWith(t, w).
		IsSuccess().
		JSONPathEqual("wait_seconds", 5).
		JSONPathEqual("handling", "lenient").
		HeaderContains(httpx.HeaderPreferenceApplied, "wait=5").
		HeaderContains(httpx.HeaderPreferenceApplied, "return=representation")
}

func TestReturnMinimal(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodGet, "/items").
		WithHeader(httpx.HeaderPrefer, "return=minimal").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusNoContent).
		Header(httpx.HeaderPreferenceApplied, "return=minimal").
		BodyEmpty()
}

func TestRespondAsync(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/jobs").
		WithHeader(httpx.HeaderPrefer, "respond-async").
		Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusAccepted).
		Header(httpx.HeaderPreferenceApplied, "respond-async").
		JSONPathEqual("status", "queued")
}

func TestJobsWithoutPreferences(t *testing.T) {
	w := zhtest.Serve(newApp(), zhtest.NewRequest(http.MethodPost, "/jobs").Build())
	zhtest.AssertWith(t, w).
		Status(http.StatusCreated).
		JSONPathEqual("status", "completed").
		HeaderNotExists(httpx.HeaderPreferenceApplied)
}
