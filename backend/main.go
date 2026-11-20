package main

import (
	"log"
	"net/http"
	"os"

	httpSwagger "github.com/swaggo/http-swagger"

	"workstation-lifecycle-api/database"
	_ "workstation-lifecycle-api/docs"
	"workstation-lifecycle-api/handlers"
	"workstation-lifecycle-api/middleware"
)

// @title АСУ жизненным циклом рабочих станций
// @version 1.0
// @description REST API управления профилями сборок, рабочими станциями и контролем целостности слоев.
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Введите токен в формате: Bearer <token>
func main() {
	if err := handlers.InitStorageDirectories(); err != nil {
		log.Fatalf("Ошибка подготовки каталогов хранения в /data: %v", err)
	}

	if err := database.InitDB(); err != nil {
		log.Fatalf("Ошибка инициализации БД: %v", err)
	}
	defer database.CloseDB()

	mux := http.NewServeMux()

	mux.Handle("GET /swagger/", httpSwagger.WrapHandler)

	// Пользователи и сессии
	mux.HandleFunc("POST /api/v1/auth/login", handlers.Login)
	mux.HandleFunc("POST /api/v1/auth/logout", middleware.RequireAuth(handlers.Logout))
	mux.HandleFunc("GET /api/v1/users", middleware.RequireAuth(handlers.GetUsers))
	mux.HandleFunc("GET /api/v1/users/{id}", middleware.RequireAuth(handlers.GetUserByID))
	mux.HandleFunc("POST /api/v1/users", middleware.RequireAuth(handlers.CreateUser))
	mux.HandleFunc("PUT /api/v1/users/{id}", middleware.RequireAuth(handlers.UpdateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", middleware.RequireAuth(handlers.DeleteUser))

	// Профили сборок
	mux.HandleFunc("GET /api/v1/builds", middleware.RequireAuth(handlers.GetBuilds))
	mux.HandleFunc("POST /api/v1/builds", middleware.RequireAuth(handlers.CreateBuild))
	mux.HandleFunc("GET /api/v1/builds/{id}", middleware.RequireAuth(handlers.GetBuildByID))
	mux.HandleFunc("PUT /api/v1/builds/{id}", middleware.RequireAuth(handlers.UpdateBuild))
	mux.HandleFunc("DELETE /api/v1/builds/{id}", middleware.RequireAuth(handlers.DeleteBuild))

	// Рабочие станции, сетевая загрузка и раздача артефактов слоев
	mux.HandleFunc("GET /api/v1/workstations", middleware.RequireAuth(handlers.GetWorkstations))
	mux.HandleFunc("POST /api/v1/workstations", middleware.RequireAuth(handlers.CreateWorkstation))
	mux.HandleFunc("GET /api/v1/workstations/{id}", middleware.RequireAuth(handlers.GetWorkstationByID))
	mux.HandleFunc("PUT /api/v1/workstations/{id}/assign", middleware.RequireAuth(handlers.AssignWorkstationBuild))
	mux.HandleFunc("DELETE /api/v1/workstations/{id}", middleware.RequireAuth(handlers.DeleteWorkstation))
	mux.HandleFunc("GET /api/v1/ipxe/{mac}", handlers.GetIPXEScript)
	mux.HandleFunc("GET /api/v1/manifest/{mac}", handlers.GetWorkstationManifest)
	mux.HandleFunc("GET /api/v1/artifacts/{build_id}/{filename}", handlers.ServeBuildArtifact)

	// Телеметрия состояния слоев
	mux.HandleFunc("POST /api/v1/telemetry/report", handlers.ReportTelemetry)
	mux.HandleFunc("GET /api/v1/telemetry/workstations", middleware.RequireAuth(handlers.GetTelemetryWorkstations))
	mux.HandleFunc("GET /api/v1/telemetry/workstations/{mac}", middleware.RequireAuth(handlers.GetTelemetryWorkstationByMAC))

	port := os.Getenv("HTTP_PORT")
	if port == "" {
		port = "8080"
	}

	handler := middleware.CORS(middleware.Logger(mux))

	log.Printf("Сервер API запущен на порту :%s", port)
	if err := http.ListenAndServe(":"+port, handler); err != nil {
		log.Fatalf("Ошибка HTTP-сервера: %v", err)
	}
}
