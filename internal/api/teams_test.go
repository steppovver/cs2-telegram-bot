package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"cs2bot/internal/domain"
)

func TestGetJSONRetriesServerError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":1,"name":"A","players":[{"id":2,"name":"p"}]}]`))
	}))
	defer srv.Close()

	var got []domain.CatalogTeam
	c := NewClient("token", 1000)
	c.httpClient = srv.Client()
	if _, err := c.getPage(context.Background(), srv.URL, &got); err != nil {
		t.Fatalf("getJSON: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("запросов = %d, want 2", hits.Load())
	}
	if len(got) != 1 || got[0].Name != "A" || len(got[0].Players) != 1 {
		t.Fatalf("ответ = %+v", got)
	}
}

func TestGetJSONClientErrorNoRetry(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	var got []domain.CatalogTeam
	c := NewClient("token", 1000)
	c.httpClient = srv.Client()
	if _, err := c.getPage(context.Background(), srv.URL, &got); err == nil {
		t.Fatal("ожидалась ошибка 400")
	}
	if hits.Load() != 1 {
		t.Fatalf("запросов = %d, want 1", hits.Load())
	}
}

func TestCatalogRejectsInvalidLastPage(t *testing.T) {
	for _, last := range []string{"null", "[] garbage", `[{"id":1}]`} {
		c := NewClient("", 1000)
		calls := 0
		c.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			body := last
			if calls == 1 {
				body = `[{"id":1,"name":"A"}]`
			}
			if calls > 2 {
				t.Fatal("не остановлен обход")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		if teams, err := c.FetchTeams(t.Context()); err == nil || teams != nil {
			t.Fatalf("последняя страница %s: %v %v", last, teams, err)
		}
	}
}
