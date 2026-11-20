package models

import "time"

type User struct {
	ID             int       `json:"id" example:"1"`
	Username       string    `json:"username" example:"operator_ivanov"`
	PasswordHash   string    `json:"-"`
	Role           string    `json:"role" example:"user"`
	WorkstationIDs []int     `json:"workstation_ids"`
	CreatedAt      time.Time `json:"created_at"`
}

type LoginRequest struct {
	Username string `json:"username" example:"operator_ivanov"`
	Password string `json:"password" example:"secret123"`
}

type LoginResponse struct {
	Token     string    `json:"token"`
	User      User      `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateUserRequest struct {
	Username       string `json:"username" example:"operator_ivanov"`
	Password       string `json:"password" example:"secret123"`
	Role           string `json:"role" example:"user"`
	WorkstationIDs []int  `json:"workstation_ids" example:"1,2"`
}

type UpdateUserRequest struct {
	Username       string `json:"username" example:"operator_ivanov"`
	Password       string `json:"password" example:"newsecret123"`
	Role           string `json:"role" example:"admin"`
	WorkstationIDs []int  `json:"workstation_ids" example:"1,2"`
}
