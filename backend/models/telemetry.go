package models

import "time"

type ReportedLayer struct {
	MACAddress string    `json:"mac_address" example:"00:1a:2b:3c:4d:5e"`
	LayerName  string    `json:"layer_name" example:"10-devtools"`
	LayerType  string    `json:"layer_type" example:"sysext"`
	SHA256Hash string    `json:"sha256_hash" example:"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`
	ReportedAt time.Time `json:"reported_at"`
}

type WorkstationState struct {
	MACAddress      string          `json:"mac_address" example:"00:1a:2b:3c:4d:5e"`
	IsCompliant     bool            `json:"is_compliant" example:"true"`
	StatusText      string          `json:"status_text" example:"Соответствует эталону"`
	LastHeartbeatAt time.Time       `json:"last_heartbeat_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	ReportedLayers  []ReportedLayer `json:"reported_layers"`
}

type TelemetryLayerInput struct {
	LayerName  string `json:"layer_name" example:"10-devtools"`
	LayerType  string `json:"layer_type" example:"sysext"`
	SHA256Hash string `json:"sha256_hash" example:"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`
}

type TelemetryReportRequest struct {
	MACAddress string                `json:"mac_address" example:"00:1a:2b:3c:4d:5e"`
	Layers     []TelemetryLayerInput `json:"layers"`
}
