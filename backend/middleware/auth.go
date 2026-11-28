package middleware

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"workstation-lifecycle-api/database"
	"workstation-lifecycle-api/utils"
)

type contextKey string

const (
	UserIDKey   contextKey = "user_id"
	UsernameKey contextKey = "username"
	UserRoleKey contextKey = "user_role"
)

// Проверка токена сессии в таблице user_sessions
func RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := ExtractBearerToken(r)
		if token == "" {
			utils.WriteError(w, http.StatusUnauthorized, "Требуется авторизация")
			return
		}

		var userID int
		var username string
		var role string

		const query = `
			SELECT u.id, u.username, u.role
			FROM user_sessions s
			JOIN users u ON u.id = s.user_id
			WHERE s.token = $1
		`
		err := database.DB.QueryRowContext(r.Context(), query, token).Scan(&userID, &username, &role)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				utils.WriteError(w, http.StatusUnauthorized, "Недействительная сессия")
				return
			}
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки сессии")
			return
		}

		ctx := context.WithValue(r.Context(), UserIDKey, userID)
		ctx = context.WithValue(ctx, UsernameKey, username)
		ctx = context.WithValue(ctx, UserRoleKey, role)

		next(w, r.WithContext(ctx))
	}
}

func GetUserID(r *http.Request) int {
	if val, ok := r.Context().Value(UserIDKey).(int); ok {
		return val
	}
	return 0
}

func GetUserRole(r *http.Request) string {
	if val, ok := r.Context().Value(UserRoleKey).(string); ok {
		return strings.TrimSpace(strings.ToLower(val))
	}
	return ""
}

// Проверка роли администратора
func IsAdminRole(role string) bool {
	return strings.TrimSpace(strings.ToLower(role)) == "admin"
}

// Безусловный полный доступ для роли admin
func IsAdmin(r *http.Request) bool {
	return IsAdminRole(GetUserRole(r))
}

// Проверка прав доступа к рабочей станции в памяти (admin имеет доступ всегда, user — по списку разрешений)
func CheckUserWorkstationPermission(role string, workstationID int, allowedWorkstationIDs []int) bool {
	if IsAdminRole(role) {
		return true
	}
	if workstationID <= 0 {
		return false
	}
	for _, allowedID := range allowedWorkstationIDs {
		if allowedID == workstationID {
			return true
		}
	}
	return false
}

// Проверка прав доступа к рабочей станции: admin имеет доступ всегда, роль user — по таблице user_workstation_permissions
func CanAccessWorkstation(ctx context.Context, r *http.Request, workstationID int) (bool, error) {
	if IsAdmin(r) {
		return true, nil
	}

	userID := GetUserID(r)
	if userID <= 0 {
		return false, nil
	}

	var allowed bool
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM user_workstation_permissions
			WHERE user_id = $1 AND workstation_id = $2
		)
	`
	if err := database.DB.QueryRowContext(ctx, query, userID, workstationID).Scan(&allowed); err != nil {
		return false, err
	}
	return allowed, nil
}

// Проверка прав доступа к рабочей станции по MAC-адресу
func CanAccessWorkstationByMAC(ctx context.Context, r *http.Request, macAddress string) (bool, error) {
	if IsAdmin(r) {
		return true, nil
	}

	userID := GetUserID(r)
	if userID <= 0 {
		return false, nil
	}

	var allowed bool
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM workstations w
			JOIN user_workstation_permissions p ON p.workstation_id = w.id
			WHERE p.user_id = $1 AND w.mac_address = $2
		)
	`
	if err := database.DB.QueryRowContext(ctx, query, userID, macAddress).Scan(&allowed); err != nil {
		return false, err
	}
	return allowed, nil
}

func ExtractBearerToken(r *http.Request) string {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return authHeader
}
