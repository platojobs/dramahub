package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/platojobs/dramahub/internal/auth"
	"github.com/platojobs/dramahub/internal/repository"
)

type fakeStore struct {
	accounts  map[string]repository.Account
	nextID    uint64
	createErr error
	bindErr   error
}

func newFakeStore() *fakeStore {
	return &fakeStore{accounts: map[string]repository.Account{}, nextID: 1}
}

func (s *fakeStore) Create(_ context.Context, email, passwordHash, dataKey string) (repository.Account, error) {
	if s.createErr != nil {
		return repository.Account{}, s.createErr
	}
	if _, ok := s.accounts[email]; ok {
		return repository.Account{}, repository.ErrEmailExists
	}
	account := repository.Account{
		ID:           s.nextID,
		Email:        email,
		PasswordHash: passwordHash,
		DataKey:      dataKey,
		CreatedAt:    time.Unix(1764576000, 0).UTC(),
	}
	s.nextID++
	s.accounts[email] = account
	return account, nil
}

func (s *fakeStore) GetByEmail(_ context.Context, email string) (repository.Account, error) {
	account, ok := s.accounts[email]
	if !ok {
		return repository.Account{}, repository.ErrNotFound
	}
	return account, nil
}

func (s *fakeStore) GetByID(_ context.Context, id uint64) (repository.Account, error) {
	for _, account := range s.accounts {
		if account.ID == id {
			return account, nil
		}
	}
	return repository.Account{}, repository.ErrNotFound
}

func (s *fakeStore) BindDevice(_ context.Context, _ uint64, _ string) (repository.Account, error) {
	if s.bindErr != nil {
		return repository.Account{}, s.bindErr
	}
	return s.accounts["user@example.com"], nil
}

func newAuthRouter(t *testing.T, store *fakeStore) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tokenizer := auth.NewTokenizer(middlewareSecret, time.Hour)
	handler := auth.NewHandler(store, tokenizer, logger)

	router := gin.New()
	router.POST("/register", handler.Register)
	router.POST("/login", handler.Login)
	router.POST("/bind", auth.Required(tokenizer, store), handler.Bind)
	return router
}

func call(t *testing.T, router http.Handler, method, path, body, authorization string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return rec.Code, payload
}

func TestRegister(t *testing.T) {
	store := newFakeStore()
	router := newAuthRouter(t, store)

	code, payload := call(t, router, http.MethodPost, "/register",
		`{"email":" User@Example.com ","password":"secret123"}`, "")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	data := payload["data"].(map[string]any)
	if data["email"] != "user@example.com" {
		t.Errorf("email = %v, want normalized user@example.com", data["email"])
	}
	if _, ok := data["password_hash"]; ok {
		t.Error("response leaked password_hash")
	}

	code, payload = call(t, router, http.MethodPost, "/register",
		`{"email":"user@example.com","password":"secret123"}`, "")
	if code != http.StatusConflict || payload["code"].(float64) != 40901 {
		t.Errorf("duplicate = %d/%v, want 409/40901", code, payload["code"])
	}

	for _, body := range []string{
		`{"email":"bad-email","password":"secret123"}`,
		`{"email":"weak@example.com","password":"short1"}`,
		`{"email":"weak@example.com","password":"onlyletters"}`,
	} {
		code, payload = call(t, router, http.MethodPost, "/register", body, "")
		if code != http.StatusBadRequest || payload["code"].(float64) != 40001 {
			t.Errorf("body %s = %d/%v, want 400/40001", body, code, payload["code"])
		}
	}
}

func TestLogin(t *testing.T) {
	store := newFakeStore()
	hashed, err := auth.HashPassword("secret123")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	store.accounts["user@example.com"] = repository.Account{
		ID:           9,
		Email:        "user@example.com",
		PasswordHash: hashed,
		DataKey:      "acct-9",
	}
	router := newAuthRouter(t, store)

	for _, body := range []string{
		`{"email":"user@example.com","password":"wrongpass1"}`,
		`{"email":"missing@example.com","password":"secret123"}`,
		`{"email":"invalid","password":"secret123"}`,
	} {
		code, payload := call(t, router, http.MethodPost, "/login", body, "")
		if code != http.StatusUnauthorized || payload["code"].(float64) != 40101 {
			t.Errorf("body %s = %d/%v, want 401/40101", body, code, payload["code"])
		}
	}

	code, payload := call(t, router, http.MethodPost, "/login",
		`{"email":"USER@example.com","password":"secret123"}`, "")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	data := payload["data"].(map[string]any)
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatal("token is empty")
	}
	accountID, err := auth.NewTokenizer(middlewareSecret, time.Hour).Parse(token)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if accountID != 9 {
		t.Errorf("accountID = %d, want 9", accountID)
	}
}

func TestBind(t *testing.T) {
	store := newFakeStore()
	store.accounts["user@example.com"] = repository.Account{
		ID: 1, Email: "user@example.com", DataKey: "acct-1", BoundDeviceID: "device-abc-123",
	}
	router := newAuthRouter(t, store)
	token, _, err := auth.NewTokenizer(middlewareSecret, time.Hour).Issue(1)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	authorization := "Bearer " + token

	code, payload := call(t, router, http.MethodPost, "/bind",
		`{"device_id":"device-abc-123"}`, authorization)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	data := payload["data"].(map[string]any)
	if data["bound_device_id"] != "device-abc-123" {
		t.Errorf("bound_device_id = %v, want device-abc-123", data["bound_device_id"])
	}

	store.bindErr = repository.ErrDeviceBound
	code, payload = call(t, router, http.MethodPost, "/bind",
		`{"device_id":"device-xyz-789"}`, authorization)
	if code != http.StatusConflict || payload["code"].(float64) != 40901 {
		t.Errorf("conflict = %d/%v, want 409/40901", code, payload["code"])
	}

	code, _ = call(t, router, http.MethodPost, "/bind", `{"device_id":"bad id"}`, authorization)
	if code != http.StatusBadRequest {
		t.Errorf("bad device = %d, want 400", code)
	}
	code, _ = call(t, router, http.MethodPost, "/bind", `{"device_id":"device-abc-123"}`, "")
	if code != http.StatusUnauthorized {
		t.Errorf("missing token = %d, want 401", code)
	}
}
