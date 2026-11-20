package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Клиент для обращения к REST API бэкенда
type BackendClient struct {
	baseURL    string
	httpClient *http.Client
}

func NewBackendClient(baseURL string) *BackendClient {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = "http://backend:8080"
	}
	return &BackendClient{
		baseURL: trimmed,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

type apiErrorDTO struct {
	Error string `json:"error"`
}

type loginRequestDTO struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponseDTO struct {
	Token     string    `json:"token"`
	User      userDTO   `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

type userDTO struct {
	ID             int       `json:"id"`
	Username       string    `json:"username"`
	Role           string    `json:"role"`
	WorkstationIDs []int     `json:"workstation_ids"`
	CreatedAt      time.Time `json:"created_at"`
}

type upsertUserRequestDTO struct {
	Username       string `json:"username"`
	Password       string `json:"password,omitempty"`
	Role           string `json:"role"`
	WorkstationIDs []int  `json:"workstation_ids"`
}

type buildLayerDTO struct {
	ID            int       `json:"id"`
	BuildID       int       `json:"build_id"`
	LayerName     string    `json:"layer_name"`
	LayerType     string    `json:"layer_type"`
	ConfigContent string    `json:"config_content"`
	FilePath      string    `json:"file_path"`
	SHA256Hash    string    `json:"sha256_hash"`
	CreatedAt     time.Time `json:"created_at"`
}

type buildDTO struct {
	ID           int             `json:"id"`
	Name         string          `json:"name"`
	Status       string          `json:"status"`
	BuildLog     string          `json:"build_log"`
	ErrorMessage string          `json:"error_message"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Layers       []buildLayerDTO `json:"layers"`
}

type buildLayerInputDTO struct {
	LayerName     string `json:"layer_name"`
	LayerType     string `json:"layer_type"`
	ConfigContent string `json:"config_content"`
}

type buildUpsertRequestDTO struct {
	Name   string               `json:"name"`
	Layers []buildLayerInputDTO `json:"layers"`
}

type workstationDTO struct {
	ID               int       `json:"id"`
	MACAddress       string    `json:"mac_address"`
	Hostname         string    `json:"hostname"`
	BuildID          *int      `json:"build_id"`
	DeploymentStatus string    `json:"deployment_status"`
	WakeOnLanSent    bool      `json:"wake_on_lan_sent"`
	RegisteredAt     time.Time `json:"registered_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type createWorkstationRequestDTO struct {
	MACAddress    string `json:"mac_address"`
	Hostname      string `json:"hostname"`
	BuildID       *int   `json:"build_id,omitempty"`
	SendWakeOnLan bool   `json:"send_wake_on_lan"`
}

type assignWorkstationRequestDTO struct {
	Hostname      string `json:"hostname"`
	BuildID       int    `json:"build_id"`
	SendWakeOnLan bool   `json:"send_wake_on_lan"`
}

type reportedLayerDTO struct {
	MACAddress string    `json:"mac_address"`
	LayerName  string    `json:"layer_name"`
	LayerType  string    `json:"layer_type"`
	SHA256Hash string    `json:"sha256_hash"`
	ReportedAt time.Time `json:"reported_at"`
}

type workstationStateDTO struct {
	MACAddress      string             `json:"mac_address"`
	IsCompliant     bool               `json:"is_compliant"`
	StatusText      string             `json:"status_text"`
	LastHeartbeatAt time.Time          `json:"last_heartbeat_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
	ReportedLayers  []reportedLayerDTO `json:"reported_layers"`
}

type telemetryLayerInputDTO struct {
	LayerName  string `json:"layer_name"`
	LayerType  string `json:"layer_type"`
	SHA256Hash string `json:"sha256_hash"`
}

type telemetryReportRequestDTO struct {
	MACAddress string                   `json:"mac_address"`
	Layers     []telemetryLayerInputDTO `json:"layers"`
}

func (client *BackendClient) DoJSON(method string, path string, token string, requestBody interface{}, responseTarget interface{}) (int, error) {
	var bodyReader io.Reader
	if requestBody != nil {
		rawBytes, err := json.Marshal(requestBody)
		if err != nil {
			return 0, fmt.Errorf("ошибка сериализации JSON: %w", err)
		}
		bodyReader = bytes.NewReader(rawBytes)
	}

	fullURL := client.baseURL + path
	request, err := http.NewRequest(method, fullURL, bodyReader)
	if err != nil {
		return 0, fmt.Errorf("ошибка формирования запроса: %w", err)
	}

	if requestBody != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(token) != "" {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		return 0, fmt.Errorf("сервер API недоступен: %w", err)
	}
	defer response.Body.Close()

	responseBytes, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, fmt.Errorf("ошибка чтения ответа: %w", err)
	}

	if response.StatusCode >= 400 {
		var apiErr apiErrorDTO
		if json.Unmarshal(responseBytes, &apiErr) == nil && apiErr.Error != "" {
			return response.StatusCode, fmt.Errorf("%s", apiErr.Error)
		}
		return response.StatusCode, fmt.Errorf("ошибка запроса (HTTP %d)", response.StatusCode)
	}

	if responseTarget != nil && len(responseBytes) > 0 {
		if err := json.Unmarshal(responseBytes, responseTarget); err != nil {
			return response.StatusCode, fmt.Errorf("ошибка чтения JSON: %w", err)
		}
	}

	return response.StatusCode, nil
}

func (client *BackendClient) DoRawText(path string, token string) (int, string, error) {
	fullURL := client.baseURL + path
	request, err := http.NewRequest(http.MethodGet, fullURL, nil)
	if err != nil {
		return 0, "", err
	}
	if strings.TrimSpace(token) != "" {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		return 0, "", fmt.Errorf("сервер API недоступен: %w", err)
	}
	defer response.Body.Close()

	rawBytes, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, "", err
	}
	return response.StatusCode, string(rawBytes), nil
}
