package models

import "time"

type BuildLayer struct {
	ID            int       `json:"id" example:"1"`
	BuildID       int       `json:"build_id" example:"1"`
	LayerName     string    `json:"layer_name" example:"10-devtools"`
	LayerType     string    `json:"layer_type" example:"sysext"`
	ConfigContent string    `json:"config_content" example:"[Distribution]\nDistribution=fedora\nRelease=41\n[Content]\nPackages=git,gcc"`
	FilePath      string    `json:"file_path" example:"/data/artifacts/builds/1/10-devtools.sysext.raw"`
	SHA256Hash    string    `json:"sha256_hash" example:"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"`
	CreatedAt     time.Time `json:"created_at"`
}

type Build struct {
	ID           int          `json:"id" example:"1"`
	Name         string       `json:"name" example:"fedora-41-workstation"`
	Status       string       `json:"status" example:"ready"`
	BuildLog     string       `json:"build_log" example:"Сборка слоев завершена"`
	ErrorMessage string       `json:"error_message" example:""`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Layers       []BuildLayer `json:"layers"`
}

type BuildLayerInput struct {
	LayerName     string `json:"layer_name" example:"10-devtools"`
	LayerType     string `json:"layer_type" example:"sysext"`
	ConfigContent string `json:"config_content" example:"[Distribution]\nDistribution=fedora\nRelease=41\n[Content]\nPackages=git,gcc"`
}

type BuildUpsertRequest struct {
	Name   string            `json:"name" example:"fedora-41-workstation"`
	Layers []BuildLayerInput `json:"layers"`
}
