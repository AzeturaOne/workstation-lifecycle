package models

import "time"

type Workstation struct {
	ID               int       `json:"id" example:"1"`
	MACAddress       string    `json:"mac_address" example:"00:1a:2b:3c:4d:5e"`
	Hostname         string    `json:"hostname" example:"ws-01"`
	BuildID          *int      `json:"build_id" example:"1"`
	DeploymentStatus string    `json:"deployment_status" example:"assigned"`
	WakeOnLanSent    bool      `json:"wake_on_lan_sent" example:"true"`
	RegisteredAt     time.Time `json:"registered_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type CreateWorkstationRequest struct {
	MACAddress    string `json:"mac_address" example:"00:1a:2b:3c:4d:5e"`
	Hostname      string `json:"hostname" example:"ws-01"`
	BuildID       *int   `json:"build_id" example:"1"`
	SendWakeOnLan bool   `json:"send_wake_on_lan" example:"false"`
}

type AssignWorkstationRequest struct {
	Hostname      string `json:"hostname" example:"ws-01"`
	BuildID       int    `json:"build_id" example:"1"`
	SendWakeOnLan bool   `json:"send_wake_on_lan" example:"true"`
}

type ManifestLayerItem struct {
	LayerName   string `json:"layer_name" example:"10-devtools"`
	LayerType   string `json:"layer_type" example:"sysext"`
	FilePath    string `json:"file_path" example:"/data/artifacts/builds/1/10-devtools.sysext.raw"`
	DownloadURL string `json:"download_url" example:"http://localhost:8080/api/v1/artifacts/1/10-devtools.sysext.raw"`
	SHA256Hash  string `json:"sha256_hash" example:"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`
}

type WorkstationManifest struct {
	MACAddress string              `json:"mac_address" example:"00:1a:2b:3c:4d:5e"`
	Hostname   string              `json:"hostname" example:"ws-01"`
	BuildID    int                 `json:"build_id" example:"1"`
	BuildName  string              `json:"build_name" example:"fedora-41-workstation"`
	Layers     []ManifestLayerItem `json:"layers"`
}
