package backstage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func serve(t *testing.T, status int, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", "", time.Second)
}

func TestValidate(t *testing.T) {
	ctx := context.Background()
	entity := map[string]any{"kind": "Component"}

	res, err := serve(t, 200, "").Validate(ctx, "file:/x", entity)
	if err != nil || !res.Valid {
		t.Fatalf("200: res=%+v err=%v", res, err)
	}

	res, err = serve(t, 400, `{"errors":[{"name":"A","message":"m1"},{"name":"B","message":"m2"}]}`).Validate(ctx, "file:/x", entity)
	if err != nil || res.Valid || len(res.Problems) != 2 {
		t.Fatalf("400 errors[]: res=%+v err=%v", res, err)
	}

	res, err = serve(t, 400, `{"error":{"name":"InputError","message":"bad"}}`).Validate(ctx, "file:/x", entity)
	if err != nil || res.Valid || res.Problems[0].Message != "bad" {
		t.Fatalf("400 error{}: res=%+v err=%v", res, err)
	}

	res, err = serve(t, 400, `not json`).Validate(ctx, "file:/x", entity)
	if err != nil || res.Valid || res.Problems[0].Message != "not json" {
		t.Fatalf("400 raw: res=%+v err=%v", res, err)
	}

	if _, err = serve(t, 401, "").Validate(ctx, "file:/x", entity); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("401: err=%v", err)
	}
	if _, err = serve(t, 500, "boom").Validate(ctx, "file:/x", entity); err == nil {
		t.Fatal("500: expected error")
	}
}
