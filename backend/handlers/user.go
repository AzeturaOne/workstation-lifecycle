package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"workstation-lifecycle-api/database"
	"workstation-lifecycle-api/middleware"
	"workstation-lifecycle-api/models"
	"workstation-lifecycle-api/utils"
)

// Login godoc
// @Summary Вход в систему
// @Description Проверяет логин и пароль и создает новую сессию
// @Tags users
// @Accept json
// @Produce json
// @Param request body models.LoginRequest true "Учетные данные"
// @Success 200 {object} models.LoginResponse
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/auth/login [post]
func Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	username := strings.TrimSpace(req.Username)
	if username == "" || req.Password == "" {
		utils.WriteError(w, http.StatusUnauthorized, "Неверное имя пользователя или пароль")
		return
	}

	var user models.User
	const userQuery = `
		SELECT id, username, password_hash, role, created_at
		FROM users
		WHERE username = $1
	`
	err := database.DB.QueryRowContext(r.Context(), userQuery, username).Scan(
		&user.ID,
		&user.Username,
		&user.PasswordHash,
		&user.Role,
		&user.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusUnauthorized, "Неверное имя пользователя или пароль")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка запроса пользователя")
		return
	}

	if !verifyPassword(req.Password, user.PasswordHash) {
		utils.WriteError(w, http.StatusUnauthorized, "Неверное имя пользователя или пароль")
		return
	}

	permRows, err := database.DB.QueryContext(
		r.Context(),
		`SELECT workstation_id FROM user_workstation_permissions WHERE user_id = $1 ORDER BY workstation_id ASC`,
		user.ID,
	)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения прав доступа")
		return
	}
	defer permRows.Close()

	user.WorkstationIDs = []int{}
	for permRows.Next() {
		var wsID int
		if err := permRows.Scan(&wsID); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения прав доступа")
			return
		}
		user.WorkstationIDs = append(user.WorkstationIDs, wsID)
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка генерации токена")
		return
	}
	token := hex.EncodeToString(tokenBytes)

	var sessionCreatedAt time.Time
	const insertSessionQuery = `
		INSERT INTO user_sessions (token, user_id)
		VALUES ($1, $2)
		RETURNING created_at
	`
	if err := database.DB.QueryRowContext(r.Context(), insertSessionQuery, token, user.ID).Scan(&sessionCreatedAt); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения сессии")
		return
	}

	utils.WriteJSON(w, http.StatusOK, models.LoginResponse{
		Token:     token,
		User:      user,
		CreatedAt: sessionCreatedAt,
	})
}

// Logout godoc
// @Summary Завершение сессии
// @Description Удаляет токен текущей сессии
// @Tags users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} utils.MessageResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/auth/logout [post]
func Logout(w http.ResponseWriter, r *http.Request) {
	token := middleware.ExtractBearerToken(r)
	if _, err := database.DB.ExecContext(r.Context(), `DELETE FROM user_sessions WHERE token = $1`, token); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка удаления сессии")
		return
	}

	utils.WriteJSON(w, http.StatusOK, utils.MessageResponse{Message: "Сессия завершена"})
}

// GetUsers godoc
// @Summary Список пользователей
// @Description Возвращает список всех пользователей и их права доступа к рабочим станциям
// @Tags users
// @Produce json
// @Security BearerAuth
// @Success 200 {array} models.User
// @Failure 401 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/users [get]
func GetUsers(w http.ResponseWriter, r *http.Request) {
	const usersQuery = `
		SELECT id, username, role, created_at
		FROM users
		ORDER BY id ASC
	`
	rows, err := database.DB.QueryContext(r.Context(), usersQuery)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка получения пользователей")
		return
	}
	defer rows.Close()

	users := []models.User{}
	userIndexByID := make(map[int]int)
	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &u.CreatedAt); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения пользователя")
			return
		}
		u.WorkstationIDs = []int{}
		userIndexByID[u.ID] = len(users)
		users = append(users, u)
	}

	const permsQuery = `
		SELECT user_id, workstation_id
		FROM user_workstation_permissions
		ORDER BY user_id ASC, workstation_id ASC
	`
	permRows, err := database.DB.QueryContext(r.Context(), permsQuery)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка получения прав доступа")
		return
	}
	defer permRows.Close()

	for permRows.Next() {
		var userID, workstationID int
		if err := permRows.Scan(&userID, &workstationID); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения прав доступа")
			return
		}
		if idx, exists := userIndexByID[userID]; exists {
			users[idx].WorkstationIDs = append(users[idx].WorkstationIDs, workstationID)
		}
	}

	utils.WriteJSON(w, http.StatusOK, users)
}

// GetUserByID godoc
// @Summary Карточка пользователя по ID
// @Description Возвращает данные пользователя и список назначенных рабочих станций
// @Tags users
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID пользователя"
// @Success 200 {object} models.User
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/users/{id} [get]
func GetUserByID(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || userID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID пользователя")
		return
	}

	var u models.User
	const userSQL = `
		SELECT id, username, role, created_at
		FROM users
		WHERE id = $1
	`
	if err := database.DB.QueryRowContext(r.Context(), userSQL, userID).Scan(&u.ID, &u.Username, &u.Role, &u.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Пользователь не найден")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения пользователя")
		return
	}

	u.WorkstationIDs = []int{}
	permRows, err := database.DB.QueryContext(
		r.Context(),
		`SELECT workstation_id FROM user_workstation_permissions WHERE user_id = $1 ORDER BY workstation_id ASC`,
		u.ID,
	)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения прав доступа")
		return
	}
	defer permRows.Close()

	for permRows.Next() {
		var wsID int
		if err := permRows.Scan(&wsID); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения прав доступа")
			return
		}
		u.WorkstationIDs = append(u.WorkstationIDs, wsID)
	}

	utils.WriteJSON(w, http.StatusOK, u)
}

// CreateUser godoc
// @Summary Создание пользователя
// @Description Добавляет пользователя и сохраняет список разрешенных рабочих станций
// @Tags users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body models.CreateUserRequest true "Данные нового пользователя"
// @Success 201 {object} models.User
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 409 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/users [post]
func CreateUser(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAdmin(r) {
		utils.WriteError(w, http.StatusForbidden, "Создание пользователей доступно только администратору")
		return
	}

	var req models.CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	username := strings.TrimSpace(req.Username)
	if username == "" || strings.TrimSpace(req.Password) == "" {
		utils.WriteError(w, http.StatusBadRequest, "Имя пользователя и пароль обязательны")
		return
	}

	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "user"
	}

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка старта транзакции")
		return
	}
	defer func() { _ = tx.Rollback() }()

	var createdUser models.User
	const insertUserSQL = `
		INSERT INTO users (username, password_hash, role)
		VALUES ($1, $2, $3)
		RETURNING id, username, role, created_at
	`
	err = tx.QueryRowContext(r.Context(), insertUserSQL, username, hashPassword(req.Password), role).Scan(
		&createdUser.ID,
		&createdUser.Username,
		&createdUser.Role,
		&createdUser.CreatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			utils.WriteError(w, http.StatusConflict, "Пользователь с таким именем уже существует")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка создания пользователя")
		return
	}

	createdUser.WorkstationIDs = []int{}
	if len(req.WorkstationIDs) > 0 {
		valueStrings := make([]string, 0, len(req.WorkstationIDs))
		valueArgs := make([]interface{}, 0, len(req.WorkstationIDs)*2)
		argIndex := 1
		for _, wsID := range req.WorkstationIDs {
			if wsID <= 0 {
				continue
			}
			valueStrings = append(valueStrings, fmt.Sprintf("($%d, $%d)", argIndex, argIndex+1))
			valueArgs = append(valueArgs, createdUser.ID, wsID)
			createdUser.WorkstationIDs = append(createdUser.WorkstationIDs, wsID)
			argIndex += 2
		}
		if len(valueStrings) > 0 {
			batchInsertSQL := fmt.Sprintf(
				"INSERT INTO user_workstation_permissions (user_id, workstation_id) VALUES %s ON CONFLICT DO NOTHING",
				strings.Join(valueStrings, ", "),
			)
			if _, err := tx.ExecContext(r.Context(), batchInsertSQL, valueArgs...); err != nil {
				utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения прав доступа")
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка фиксации транзакции")
		return
	}

	utils.WriteJSON(w, http.StatusCreated, createdUser)
}

// UpdateUser godoc
// @Summary Обновление пользователя
// @Description Изменяет учетные данные пользователя и список разрешенных рабочих станций
// @Tags users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID пользователя"
// @Param request body models.UpdateUserRequest true "Обновленные данные"
// @Success 200 {object} models.User
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 409 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/users/{id} [put]
func UpdateUser(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || userID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID пользователя")
		return
	}

	isAdmin := middleware.IsAdmin(r)
	if !isAdmin && middleware.GetUserID(r) != userID {
		utils.WriteError(w, http.StatusForbidden, "Недостаточно прав для изменения другого пользователя")
		return
	}

	var req models.UpdateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	username := strings.TrimSpace(req.Username)
	role := strings.TrimSpace(strings.ToLower(req.Role))
	if username == "" {
		utils.WriteError(w, http.StatusBadRequest, "Имя пользователя обязательно")
		return
	}

	var existingRole string
	if err := database.DB.QueryRowContext(r.Context(), `SELECT role FROM users WHERE id = $1`, userID).Scan(&existingRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Пользователь не найден")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения пользователя")
		return
	}

	if !isAdmin {
		if role != "" && role != strings.ToLower(strings.TrimSpace(existingRole)) {
			utils.WriteError(w, http.StatusForbidden, "Изменение роли доступно только администратору")
			return
		}
		role = existingRole
	} else if role == "" {
		utils.WriteError(w, http.StatusBadRequest, "Роль обязательна")
		return
	}

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка старта транзакции")
		return
	}
	defer func() { _ = tx.Rollback() }()

	var updatedUser models.User
	if strings.TrimSpace(req.Password) != "" {
		const updateWithPasswordSQL = `
			UPDATE users
			SET username = $1, password_hash = $2, role = $3
			WHERE id = $4
			RETURNING id, username, role, created_at
		`
		err = tx.QueryRowContext(r.Context(), updateWithPasswordSQL, username, hashPassword(req.Password), role, userID).Scan(
			&updatedUser.ID,
			&updatedUser.Username,
			&updatedUser.Role,
			&updatedUser.CreatedAt,
		)
	} else {
		const updateWithoutPasswordSQL = `
			UPDATE users
			SET username = $1, role = $2
			WHERE id = $3
			RETURNING id, username, role, created_at
		`
		err = tx.QueryRowContext(r.Context(), updateWithoutPasswordSQL, username, role, userID).Scan(
			&updatedUser.ID,
			&updatedUser.Username,
			&updatedUser.Role,
			&updatedUser.CreatedAt,
		)
	}

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Пользователь не найден")
			return
		}
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			utils.WriteError(w, http.StatusConflict, "Пользователь с таким именем уже существует")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка обновления пользователя")
		return
	}

	updatedUser.WorkstationIDs = []int{}
	if isAdmin {
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM user_workstation_permissions WHERE user_id = $1`, userID); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка обновления прав доступа")
			return
		}

		if len(req.WorkstationIDs) > 0 {
			valueStrings := make([]string, 0, len(req.WorkstationIDs))
			valueArgs := make([]interface{}, 0, len(req.WorkstationIDs)*2)
			argIndex := 1
			for _, wsID := range req.WorkstationIDs {
				if wsID <= 0 {
					continue
				}
				valueStrings = append(valueStrings, fmt.Sprintf("($%d, $%d)", argIndex, argIndex+1))
				valueArgs = append(valueArgs, userID, wsID)
				updatedUser.WorkstationIDs = append(updatedUser.WorkstationIDs, wsID)
				argIndex += 2
			}
			if len(valueStrings) > 0 {
				batchInsertSQL := fmt.Sprintf(
					"INSERT INTO user_workstation_permissions (user_id, workstation_id) VALUES %s ON CONFLICT DO NOTHING",
					strings.Join(valueStrings, ", "),
				)
				if _, err := tx.ExecContext(r.Context(), batchInsertSQL, valueArgs...); err != nil {
					utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения прав доступа")
					return
				}
			}
		}
	} else {
		permRows, permErr := tx.QueryContext(
			r.Context(),
			`SELECT workstation_id FROM user_workstation_permissions WHERE user_id = $1 ORDER BY workstation_id ASC`,
			userID,
		)
		if permErr == nil {
			defer permRows.Close()
			for permRows.Next() {
				var wsID int
				if permRows.Scan(&wsID) == nil {
					updatedUser.WorkstationIDs = append(updatedUser.WorkstationIDs, wsID)
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка фиксации транзакции")
		return
	}

	utils.WriteJSON(w, http.StatusOK, updatedUser)
}

// DeleteUser godoc
// @Summary Удаление пользователя
// @Description Удаляет пользователя по ID
// @Tags users
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID пользователя"
// @Success 200 {object} utils.MessageResponse
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/users/{id} [delete]
func DeleteUser(w http.ResponseWriter, r *http.Request) {
	if !middleware.IsAdmin(r) {
		utils.WriteError(w, http.StatusForbidden, "Удаление пользователей доступно только администратору")
		return
	}

	userID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || userID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID пользователя")
		return
	}

	result, err := database.DB.ExecContext(r.Context(), `DELETE FROM users WHERE id = $1`, userID)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка удаления пользователя")
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		utils.WriteError(w, http.StatusNotFound, "Пользователь не найден")
		return
	}

	utils.WriteJSON(w, http.StatusOK, utils.MessageResponse{Message: "Пользователь удален"})
}

func hashPassword(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func verifyPassword(plain string, expectedHash string) bool {
	if plain == "" || expectedHash == "" {
		return false
	}
	actualHash := hashPassword(plain)
	return subtle.ConstantTimeCompare([]byte(actualHash), []byte(strings.ToLower(strings.TrimSpace(expectedHash)))) == 1
}
