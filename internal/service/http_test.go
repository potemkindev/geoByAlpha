package service

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	geoalpha "geo-by-alpha"
)

type fakeIndex struct{}

func (fakeIndex) Search(ctx context.Context, req geoalpha.SearchRequest) ([]geoalpha.Place, error) {
	if req.Query == "bad" {
		return nil, geoalpha.ErrInvalidRequest
	}
	return []geoalpha.Place{}, nil
}
func (fakeIndex) Place(ctx context.Context, id int64, lang string) (geoalpha.Place, error) {
	return geoalpha.Place{}, geoalpha.ErrNotFound
}
func (fakeIndex) Ready(context.Context) error { return nil }
func (fakeIndex) Metadata() geoalpha.Metadata { return geoalpha.Metadata{} }

func TestHTTPResponses(t *testing.T) {
	h := NewHandler(fakeIndex{}, time.Second)
	for _, tc := range []struct {
		path   string
		status int
		code   string
	}{
		{"/v1/search?q=aa", 200, ""}, {"/v1/search?q=bad", 400, "invalid_request"}, {"/v1/search?q=aa&limit=0", 400, "invalid_request"}, {"/v1/places/12", 404, "not_found"}, {"/v1/places/no", 400, "invalid_request"}, {"/healthz", 200, ""}, {"/v1/meta", 200, ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status %d body %s", w.Code, w.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tc.code != "" && body["code"] != tc.code {
				t.Fatalf("body %v", body)
			}
			if tc.path == "/v1/search?q=aa" {
				if _, ok := body["results"].([]any); !ok {
					t.Fatalf("results: %v", body)
				}
			}
		})
	}
}

type recordingIndex struct {
	fakeIndex
	request  geoalpha.SearchRequest
	deadline bool
}

func (i *recordingIndex) Search(ctx context.Context, req geoalpha.SearchRequest) ([]geoalpha.Place, error) {
	i.request = req
	_, i.deadline = ctx.Deadline()
	return nil, nil
}
func TestSearchForwardsParametersAndDeadline(t *testing.T) {
	i := &recordingIndex{}
	w := httptest.NewRecorder()
	NewHandler(i, time.Second).ServeHTTP(w, httptest.NewRequest("GET", "/v1/search?q=mos&lang=en&country=RU&limit=7", nil))
	if w.Code != 200 || w.Body.String() != "{\"results\":[]}\n" {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if i.request.Query != "mos" || i.request.Language != "en" || i.request.Country != "RU" || i.request.Limit != 7 || !i.deadline {
		t.Fatalf("request %+v, deadline %v", i.request, i.deadline)
	}
}
func TestMethodAndContentType(t *testing.T) {
	w := httptest.NewRecorder()
	NewHandler(fakeIndex{}, time.Second).ServeHTTP(w, httptest.NewRequest("POST", "/v1/search", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "GET" || w.Header().Get("Content-Type") != "application/json; charset=utf-8" || w.Body.String() != "{\"code\":\"method_not_allowed\"}\n" {
		t.Fatalf("response: %d %v %s", w.Code, w.Header(), w.Body.String())
	}
}
