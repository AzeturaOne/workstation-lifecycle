package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"workstation-lifecycle-api/database"
	"workstation-lifecycle-api/middleware"
	"workstation-lifecycle-api/models"
	"workstation-lifecycle-api/utils"
)

// ReportTelemetry godoc
// @Summary Прием отчета от агента рабочей станции
// @Description Сверяет фактические контрольные суммы слоев с эталонной сборкой и сохраняет результат
// @Tags telemetry
// @Accept json
// @Produce json
// @Param request body models.TelemetryReportRequest true "Отчет агента со списком слоев"
// @Success 200 {object} models.WorkstationState
// @Failure 400 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/telemetry/report [post]
func ReportTelemetry(w http.ResponseWriter, r *http.Request) {
	var req models.TelemetryReportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	macAddress := NormalizeMAC(req.MACAddress)
	if macAddress == "" {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат MAC-адреса")
		return
	}

	for _, l := range req.Layers {
		if strings.TrimSpace(l.LayerName) == "" {
			utils.WriteError(w, http.StatusBadRequest, "Имя слоя в отчете не может быть пустым")
			return
		}
	}

	var buildID sql.NullInt64
	err := database.DB.QueryRowContext(
		r.Context(),
		`SELECT build_id FROM workstations WHERE mac_address = $1`,
		macAddress,
	).Scan(&buildID)

	isCompliant := false
	statusText := ""

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			statusText = "Рабочая станция не зарегистрирована"
		} else {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки рабочей станции")
			return
		}
	} else if !buildID.Valid {
		statusText = "Профиль сборки не назначен"
	} else {
		expectedRows, err := database.DB.QueryContext(
			r.Context(),
			`SELECT layer_name, sha256_hash FROM build_layers WHERE build_id = $1`,
			buildID.Int64,
		)
		if err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения эталонных слоев")
			return
		}
		defer expectedRows.Close()

		expectedHashes := make(map[string]string)
		for expectedRows.Next() {
			var layerName, sha256Hash string
			if err := expectedRows.Scan(&layerName, &sha256Hash); err != nil {
				utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения эталонного слоя")
				return
			}
			expectedHashes[layerName] = strings.ToLower(strings.TrimSpace(sha256Hash))
		}

		isCompliant, statusText = evaluateCompliance(req.Layers, expectedHashes)
	}

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка старта транзакции")
		return
	}
	defer func() { _ = tx.Rollback() }()

	var state models.WorkstationState
	const upsertStateSQL = `
		INSERT INTO workstation_states (mac_address, is_compliant, status_text, last_heartbeat_at, updated_at)
		VALUES ($1, $2, $3, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON CONFLICT (mac_address) DO UPDATE SET
			is_compliant = EXCLUDED.is_compliant,
			status_text = EXCLUDED.status_text,
			last_heartbeat_at = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP
		RETURNING mac_address, is_compliant, status_text, last_heartbeat_at, updated_at
	`
	if err := tx.QueryRowContext(r.Context(), upsertStateSQL, macAddress, isCompliant, statusText).Scan(
		&state.MACAddress,
		&state.IsCompliant,
		&state.StatusText,
		&state.LastHeartbeatAt,
		&state.UpdatedAt,
	); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения статуса рабочей станции")
		return
	}

	if _, err := tx.ExecContext(r.Context(), `DELETE FROM reported_layers WHERE mac_address = $1`, macAddress); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка обновления слоев телеметрии")
		return
	}

	state.ReportedLayers = []models.ReportedLayer{}
	if len(req.Layers) > 0 {
		valueStrings := make([]string, 0, len(req.Layers))
		valueArgs := make([]interface{}, 0, len(req.Layers)*4)
		argIdx := 1
		for _, item := range req.Layers {
			valueStrings = append(
				valueStrings,
				fmt.Sprintf("($%d, $%d, $%d, $%d)", argIdx, argIdx+1, argIdx+2, argIdx+3),
			)
			valueArgs = append(
				valueArgs,
				macAddress,
				strings.TrimSpace(item.LayerName),
				strings.TrimSpace(strings.ToLower(item.LayerType)),
				strings.TrimSpace(strings.ToLower(item.SHA256Hash)),
			)
			argIdx += 4
		}

		batchInsertSQL := fmt.Sprintf(`
			INSERT INTO reported_layers (mac_address, layer_name, layer_type, sha256_hash)
			VALUES %s
			RETURNING mac_address, layer_name, layer_type, sha256_hash, reported_at
		`, strings.Join(valueStrings, ", "))

		layerRows, err := tx.QueryContext(r.Context(), batchInsertSQL, valueArgs...)
		if err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения слоев телеметрии")
			return
		}
		defer layerRows.Close()

		for layerRows.Next() {
			var rl models.ReportedLayer
			if err := layerRows.Scan(&rl.MACAddress, &rl.LayerName, &rl.LayerType, &rl.SHA256Hash, &rl.ReportedAt); err != nil {
				utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения сохраненного слоя")
				return
			}
			state.ReportedLayers = append(state.ReportedLayers, rl)
		}
	}

	if err := tx.Commit(); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка фиксации транзакции")
		return
	}

	utils.WriteJSON(w, http.StatusOK, state)
}

// GetTelemetryWorkstations godoc
// @Summary Статус соответствия всех рабочих станций
// @Description Возвращает актуальное состояние и перечень репортированных слоев по всем рабочим станциям
// @Tags telemetry
// @Produce json
// @Security BearerAuth
// @Success 200 {array} models.WorkstationState
// @Failure 401 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/telemetry/workstations [get]
func GetTelemetryWorkstations(w http.ResponseWriter, r *http.Request) {
	var rows *sql.Rows
	var err error

	if middleware.IsAdmin(r) {
		const adminStatesSQL = `
			SELECT mac_address, is_compliant, status_text, last_heartbeat_at, updated_at
			FROM workstation_states
			ORDER BY mac_address ASC
		`
		rows, err = database.DB.QueryContext(r.Context(), adminStatesSQL)
	} else {
		const userStatesSQL = `
			SELECT s.mac_address, s.is_compliant, s.status_text, s.last_heartbeat_at, s.updated_at
			FROM workstation_states s
			JOIN workstations w ON w.mac_address = s.mac_address
			JOIN user_workstation_permissions p ON p.workstation_id = w.id
			WHERE p.user_id = $1
			ORDER BY s.mac_address ASC
		`
		rows, err = database.DB.QueryContext(r.Context(), userStatesSQL, middleware.GetUserID(r))
	}
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка выборки состояний")
		return
	}
	defer rows.Close()

	states := []models.WorkstationState{}
	stateIndexByMAC := make(map[string]int)
	for rows.Next() {
		var s models.WorkstationState
		if err := rows.Scan(&s.MACAddress, &s.IsCompliant, &s.StatusText, &s.LastHeartbeatAt, &s.UpdatedAt); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения статуса рабочей станции")
			return
		}
		s.ReportedLayers = []models.ReportedLayer{}
		stateIndexByMAC[s.MACAddress] = len(states)
		states = append(states, s)
	}

	const reportedSQL = `
		SELECT mac_address, layer_name, layer_type, sha256_hash, reported_at
		FROM reported_layers
		ORDER BY mac_address ASC, layer_name ASC
	`
	layerRows, err := database.DB.QueryContext(r.Context(), reportedSQL)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка выборки слоев телеметрии")
		return
	}
	defer layerRows.Close()

	for layerRows.Next() {
		var rl models.ReportedLayer
		if err := layerRows.Scan(&rl.MACAddress, &rl.LayerName, &rl.LayerType, &rl.SHA256Hash, &rl.ReportedAt); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоя телеметрии")
			return
		}
		if idx, exists := stateIndexByMAC[rl.MACAddress]; exists {
			states[idx].ReportedLayers = append(states[idx].ReportedLayers, rl)
		}
	}

	utils.WriteJSON(w, http.StatusOK, states)
}

// GetTelemetryWorkstationByMAC godoc
// @Summary Статус соответствия рабочей станции по MAC-адресу
// @Description Возвращает статус соответствия и список фактических слоев выбранной рабочей станции
// @Tags telemetry
// @Produce json
// @Security BearerAuth
// @Param mac path string true "MAC-адрес рабочей станции"
// @Success 200 {object} models.WorkstationState
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/telemetry/workstations/{mac} [get]
func GetTelemetryWorkstationByMAC(w http.ResponseWriter, r *http.Request) {
	macAddress := NormalizeMAC(r.PathValue("mac"))
	if macAddress == "" {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат MAC-адреса")
		return
	}

	allowed, permErr := middleware.CanAccessWorkstationByMAC(r.Context(), r, macAddress)
	if permErr != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки прав доступа")
		return
	}
	if !allowed {
		utils.WriteError(w, http.StatusForbidden, "Нет прав доступа к данной рабочей станции")
		return
	}

	var state models.WorkstationState
	const stateSQL = `
		SELECT mac_address, is_compliant, status_text, last_heartbeat_at, updated_at
		FROM workstation_states
		WHERE mac_address = $1
	`
	err := database.DB.QueryRowContext(r.Context(), stateSQL, macAddress).Scan(
		&state.MACAddress,
		&state.IsCompliant,
		&state.StatusText,
		&state.LastHeartbeatAt,
		&state.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Данные телеметрии не найдены")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения статуса рабочей станции")
		return
	}

	state.ReportedLayers = []models.ReportedLayer{}
	const layersSQL = `
		SELECT mac_address, layer_name, layer_type, sha256_hash, reported_at
		FROM reported_layers
		WHERE mac_address = $1
		ORDER BY layer_name ASC
	`
	rows, err := database.DB.QueryContext(r.Context(), layersSQL, macAddress)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоев телеметрии")
		return
	}
	defer rows.Close()

	for rows.Next() {
		var rl models.ReportedLayer
		if err := rows.Scan(&rl.MACAddress, &rl.LayerName, &rl.LayerType, &rl.SHA256Hash, &rl.ReportedAt); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоя телеметрии")
			return
		}
		state.ReportedLayers = append(state.ReportedLayers, rl)
	}

	utils.WriteJSON(w, http.StatusOK, state)
}

func evaluateCompliance(reported []models.TelemetryLayerInput, expectedHashes map[string]string) (bool, string) {
	reportedMap := make(map[string]string, len(reported))
	for _, item := range reported {
		reportedMap[strings.TrimSpace(item.LayerName)] = strings.ToLower(strings.TrimSpace(item.SHA256Hash))
	}

	diffs := []string{}
	for expectedName, expectedHash := range expectedHashes {
		actualHash, exists := reportedMap[expectedName]
		if !exists {
			diffs = append(diffs, fmt.Sprintf("отсутствует слой '%s'", expectedName))
			continue
		}
		if actualHash != expectedHash {
			diffs = append(diffs, fmt.Sprintf("не совпадает контрольная сумма слоя '%s'", expectedName))
		}
	}

	for reportedName := range reportedMap {
		if _, exists := expectedHashes[reportedName]; !exists {
			diffs = append(diffs, fmt.Sprintf("незарегистрированный слой '%s'", reportedName))
		}
	}

	if len(diffs) > 0 {
		return false, "Обнаружено отклонение: " + strings.Join(diffs, "; ")
	}
	return true, fmt.Sprintf("Соответствует эталону (слоев: %d)", len(expectedHashes))
}
