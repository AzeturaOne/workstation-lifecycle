package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	backendURL := os.Getenv("BACKEND_API_URL")
	if backendURL == "" {
		backendURL = "http://backend:8080"
	}

	port := os.Getenv("FRONTEND_PORT")
	if port == "" {
		port = "3000"
	}

	app, err := NewFrontendApp(backendURL)
	if err != nil {
		log.Fatalf("Ошибка инициализации интерфейса: %v", err)
	}

	mux := http.NewServeMux()

	// Вход и выход
	mux.HandleFunc("GET /", app.HandleIndex)
	mux.HandleFunc("GET /login", app.HandleLoginPage)
	mux.HandleFunc("POST /login", app.HandleLoginSubmit)
	mux.HandleFunc("POST /logout", app.HandleLogout)

	// Профили сборок: список, карточка, создание и редактирование
	mux.HandleFunc("GET /builds", app.HandleBuildsList)
	mux.HandleFunc("GET /builds/new", app.HandleBuildNewPage)
	mux.HandleFunc("GET /builds/{id}", app.HandleBuildDetail)
	mux.HandleFunc("GET /builds/{id}/edit", app.HandleBuildEditPage)
	mux.HandleFunc("POST /builds/save", app.HandleBuildSave)
	mux.HandleFunc("POST /builds/action/edit", app.HandleBuildsActionEdit)
	mux.HandleFunc("POST /builds/action/delete", app.HandleBuildsActionDelete)

	// Рабочие станции: список, карточка с телеметрией, создание и редактирование
	mux.HandleFunc("GET /workstations", app.HandleWorkstationsList)
	mux.HandleFunc("GET /workstations/new", app.HandleWorkstationNewPage)
	mux.HandleFunc("GET /workstations/{id}", app.HandleWorkstationDetail)
	mux.HandleFunc("GET /workstations/{id}/edit", app.HandleWorkstationEditPage)
	mux.HandleFunc("POST /workstations/save", app.HandleWorkstationSave)
	mux.HandleFunc("POST /workstations/action/edit", app.HandleWorkstationsActionEdit)
	mux.HandleFunc("POST /workstations/action/delete", app.HandleWorkstationsActionDelete)
	mux.HandleFunc("POST /workstations/action/assign", app.HandleWorkstationsActionAssign)
	mux.HandleFunc("POST /workstations/action/wake", app.HandleWorkstationsActionWake)
	mux.HandleFunc("POST /workstations/{id}/telemetry", app.HandleWorkstationTelemetrySubmit)

	// Пользователи: список, карточка, создание и редактирование
	mux.HandleFunc("GET /users", app.HandleUsersList)
	mux.HandleFunc("GET /users/new", app.HandleUserNewPage)
	mux.HandleFunc("GET /users/{id}", app.HandleUserDetail)
	mux.HandleFunc("GET /users/{id}/edit", app.HandleUserEditPage)
	mux.HandleFunc("POST /users/save", app.HandleUserSave)
	mux.HandleFunc("POST /users/action/edit", app.HandleUsersActionEdit)
	mux.HandleFunc("POST /users/action/delete", app.HandleUsersActionDelete)

	log.Printf("Веб-интерфейс запущен на порту :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatalf("Ошибка HTTP-сервера: %v", err)
	}
}
