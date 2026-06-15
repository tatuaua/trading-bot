package news

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSearchBuildsEverythingRequestAndParsesArticles(t *testing.T) {
	var gotQuery string
	var gotAPIKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/everything" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		gotQuery = r.URL.Query().Get("q")
		gotAPIKey = r.Header.Get("X-Api-Key")
		if r.URL.Query().Get("sortBy") != "publishedAt" {
			t.Fatalf("expected sortBy=publishedAt, got %q", r.URL.Query().Get("sortBy"))
		}
		if r.URL.Query().Get("language") != "en" {
			t.Fatalf("expected language=en, got %q", r.URL.Query().Get("language"))
		}
		if r.URL.Query().Get("pageSize") != "7" {
			t.Fatalf("expected pageSize=7, got %q", r.URL.Query().Get("pageSize"))
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"articles": []map[string]any{
				{
					"source":      map[string]string{"name": "Example"},
					"author":      "Reporter",
					"title":       "Tesla expands production",
					"description": "Factory update",
					"url":         "https://example.test/story",
					"publishedAt": "2026-06-15T10:00:00Z",
					"content":     "Story content",
				},
			},
		})
	}))
	defer server.Close()

	client := NewClientWithBaseURL("test-key", server.URL, server.Client())
	articles, err := client.Search(context.Background(), SearchOptions{
		Query:    "Tesla OR TSLA",
		From:     time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC),
		PageSize: 7,
	})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}

	if gotQuery != "Tesla OR TSLA" {
		t.Fatalf("unexpected query %q", gotQuery)
	}
	if gotAPIKey != "test-key" {
		t.Fatalf("unexpected api key header %q", gotAPIKey)
	}
	if len(articles) != 1 || articles[0].Source != "Example" || articles[0].Title != "Tesla expands production" {
		t.Fatalf("unexpected articles: %+v", articles)
	}
}

func TestSearchReturnsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":  "error",
			"message": "bad key",
		})
	}))
	defer server.Close()

	client := NewClientWithBaseURL("test-key", server.URL, server.Client())
	if _, err := client.Search(context.Background(), SearchOptions{Query: "TSLA", From: time.Now(), PageSize: 1}); err == nil {
		t.Fatal("expected error")
	}
}
