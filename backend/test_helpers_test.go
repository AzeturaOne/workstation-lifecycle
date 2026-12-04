package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"workstation-lifecycle-api/models"
)

func getTestBaseURL(t *testing.T) string {
	t.Helper()
	baseURL := strings.TrimRight(os.Getenv("TEST_API_URL"), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8081"
	}

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(baseURL + "/swagger/index.html")
	if err != nil {
		t.Skipf("Тестовый сервер %s недоступен (%v); запустите стенд командой make test-up", baseURL, err)
	}
	_ = resp.Body.Close()
	return baseURL
}

func formatPayloadForLog(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "<пусто>"
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, trimmed, "", "  ") == nil {
		return pretty.String()
	}
	return string(trimmed)
}

func sendAndLogRequest(
	t *testing.T,
	stepDescription string,
	method string,
	url string,
	token string,
	reqBody any,
	expectedStatus int,
	expectedDescription string,
) []byte {
	t.Helper()

	var bodyReader io.Reader
	var formattedReqBody string

	if reqBody != nil {
		prettyReqBytes, err := json.MarshalIndent(reqBody, "", "  ")
		if err != nil {
			t.Fatalf("ошибка сериализации тела запроса: %v", err)
		}
		formattedReqBody = string(prettyReqBytes)
		bodyReader = bytes.NewReader(prettyReqBytes)
	}

	t.Logf("================================================================================")
	t.Logf("[ШАГ] %s", stepDescription)
	t.Logf("ОТПРАВЛЕНО: %s %s", method, url)
	if formattedReqBody != "" {
		t.Logf("ТЕЛО ЗАПРОСА:\n%s", formattedReqBody)
	}
	t.Logf("ОЖИДАЕМ: HTTP %d (%s)", expectedStatus, expectedDescription)

	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		t.Fatalf("ошибка создания HTTP-запроса: %v", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("ошибка выполнения запроса %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ошибка чтения ответа %s %s: %v", method, url, err)
	}

	t.Logf("ПОЛУЧЕНО: HTTP %d", resp.StatusCode)

	if resp.StatusCode != expectedStatus {
		t.Logf("ТЕЛО ОТВЕТА:\n%s", formatPayloadForLog(respBytes))
		t.Fatalf("расхождение статуса для %s %s: ожидали %d, получили %d", method, url, expectedStatus, resp.StatusCode)
	}

	return respBytes
}

func loginAsAdmin(t *testing.T, baseURL string) string {
	t.Helper()

	adminUser := os.Getenv("INITIAL_ADMIN_USER")
	if adminUser == "" {
		adminUser = "admin"
	}
	adminPass := os.Getenv("INITIAL_ADMIN_PASSWORD")
	if adminPass == "" {
		adminPass = "admin"
	}

	loginRaw := sendAndLogRequest(
		t,
		"Вход в систему под учетной записью администратора",
		http.MethodPost,
		baseURL+"/api/v1/auth/login",
		"",
		models.LoginRequest{
			Username: adminUser,
			Password: adminPass,
		},
		http.StatusOK,
		"успешная выдача Bearer-токена сессии",
	)

	var resp models.LoginResponse
	if err := json.Unmarshal(loginRaw, &resp); err != nil || resp.Token == "" {
		t.Fatalf("ожидался непустой токен в ответе login, ошибка: %v", err)
	}
	return resp.Token
}
