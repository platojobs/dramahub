package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/auth"
	"github.com/platojobs/dramahub/internal/repository"
)

const middlewareSecret = "fedcba9876543210fedcba9876543210"

type stubLoader struct {
	account repository.Account
	err     error
}

func (s stubLoader) GetByID(context.Context, uint64) (repository.Account, error) {
	return s.account, s.err
}

func newToken(t *testing.T, accountID uint64) string {
	t.Helper()
	token, _, err := auth.NewTokenizer(middlewareSecret, time.Hour).Issue(accountID)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	return token
}

func newEngine(middleware gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/me", middleware, func(c *gin.Context) {
		account, ok := auth.AccountFrom(c)
		if !ok {
			c.JSON(http.StatusOK, gin.H{"code": 0, "email": ""})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "email": account.Email})
	})
	return router
}

func request(t *testing.T, router http.Handler, authorization string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return rec.Code, body
}

func TestRequiredMiddleware(t *testing.T) {
	account := repository.Account{ID: 1, Email: "user@example.com", DataKey: "acct-1"}
	router := newEngine(auth.Required(auth.NewTokenizer(middlewareSecret, time.Hour), stubLoader{account: account}))

	if code, body := request(t, router, ""); code != http.StatusUnauthorized || body["code"].(float64) != 40101 {
		t.Errorf("missing token = %d/%v, want 401/40101", code, body["code"])
	}
	if code, _ := request(t, router, "Basic abc"); code != http.StatusUnauthorized {
		t.Errorf("wrong scheme = %d, want 401", code)
	}
	if code, _ := request(t, router, "Bearer broken.token.value"); code != http.StatusUnauthorized {
		t.Errorf("invalid token = %d, want 401", code)
	}

	code, body := request(t, router, "Bearer "+newToken(t, 1))
	if code != http.StatusOK {
		t.Fatalf("valid token = %d, want 200", code)
	}
	if body["email"] != account.Email {
		t.Errorf("email = %v, want %q", body["email"], account.Email)
	}
}

func TestOptionalMiddleware(t *testing.T) {
	account := repository.Account{ID: 1, Email: "user@example.com", DataKey: "acct-1"}
	router := newEngine(auth.Optional(auth.NewTokenizer(middlewareSecret, time.Hour), stubLoader{account: account}))

	// 不带 Authorization 时放行。
	code, _ := request(t, router, "")
	if code != http.StatusOK {
		t.Errorf("anonymous = %d, want 200", code)
	}
	// 带了无效 token 必须 401，不能回落到匿名规则。
	code, body := request(t, router, "Bearer broken.token.value")
	if code != http.StatusUnauthorized || body["code"].(float64) != 40101 {
		t.Errorf("invalid token = %d/%v, want 401/40101", code, body["code"])
	}
}
