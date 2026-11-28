package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"workstation-lifecycle-api/database"
	"workstation-lifecycle-api/models"
	"workstation-lifecycle-api/utils"
)

// Инициализация каталогов хранения внутри /data
func InitStorageDirectories() error {
	baseDir := getDataDir()
	requiredDirs := []string{
		filepath.Join(baseDir, "artifacts", "builds"),
		filepath.Join(baseDir, "sources"),
		filepath.Join(baseDir, "workspaces"),
		filepath.Join(baseDir, "cache", "mkosi"),
		filepath.Join(baseDir, "tmp"),
	}
	for _, dir := range requiredDirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("не удалось создать каталог %s: %w", dir, err)
		}
	}
	return nil
}

func getDataDir() string {
	if value := strings.TrimSpace(os.Getenv("DATA_DIR")); value != "" {
		return value
	}
	return "/data"
}

func getArtifactsBuildsDir() string {
	if value := strings.TrimSpace(os.Getenv("ARTIFACTS_DIR")); value != "" {
		return filepath.Join(value, "builds")
	}
	return filepath.Join(getDataDir(), "artifacts", "builds")
}

func isSkipMkosiEnabled() bool {
	val := strings.TrimSpace(strings.ToLower(os.Getenv("SKIP_MKOSI")))
	return val == "true" || val == "1" || val == "yes"
}

type prefixLineWriter struct {
	mu      sync.Mutex
	prefix  string
	target  io.Writer
	pending bytes.Buffer
}

func newPrefixLineWriter(target io.Writer, prefix string) *prefixLineWriter {
	return &prefixLineWriter{
		prefix: prefix,
		target: target,
	}
}

func (pw *prefixLineWriter) Write(p []byte) (int, error) {
	pw.mu.Lock()
	defer pw.mu.Unlock()

	totalLen := len(p)
	pw.pending.Write(p)

	for {
		data := pw.pending.Bytes()
		newlineIdx := bytes.IndexByte(data, '\n')
		if newlineIdx < 0 {
			break
		}
		line := data[:newlineIdx+1]
		_, _ = io.WriteString(pw.target, pw.prefix)
		_, _ = pw.target.Write(line)
		pw.pending.Next(newlineIdx + 1)
	}
	return totalLen, nil
}

func (pw *prefixLineWriter) Flush() {
	pw.mu.Lock()
	defer pw.mu.Unlock()

	if pw.pending.Len() > 0 {
		_, _ = io.WriteString(pw.target, pw.prefix)
		_, _ = pw.target.Write(pw.pending.Bytes())
		_, _ = io.WriteString(pw.target, "\n")
		pw.pending.Reset()
	}
}

type safeLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// GetBuilds godoc
// @Summary Список профилей сборок
// @Description Возвращает профили сборок вместе со списком их слоев
// @Tags builds
// @Produce json
// @Security BearerAuth
// @Success 200 {array} models.Build
// @Failure 401 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/builds [get]
func GetBuilds(w http.ResponseWriter, r *http.Request) {
	const buildsSQL = `
		SELECT id, name, status, COALESCE(build_log, ''), COALESCE(error_message, ''), created_at, updated_at
		FROM builds
		ORDER BY id ASC
	`
	rows, err := database.DB.QueryContext(r.Context(), buildsSQL)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка выборки профилей сборок")
		return
	}
	defer rows.Close()

	builds := []models.Build{}
	buildIndexByID := make(map[int]int)
	for rows.Next() {
		var b models.Build
		if err := rows.Scan(
			&b.ID,
			&b.Name,
			&b.Status,
			&b.BuildLog,
			&b.ErrorMessage,
			&b.CreatedAt,
			&b.UpdatedAt,
		); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения профиля сборки")
			return
		}
		b.Layers = []models.BuildLayer{}
		buildIndexByID[b.ID] = len(builds)
		builds = append(builds, b)
	}

	const layersSQL = `
		SELECT id, build_id, layer_name, layer_type, config_content, file_path, sha256_hash, created_at
		FROM build_layers
		ORDER BY id ASC
	`
	layerRows, err := database.DB.QueryContext(r.Context(), layersSQL)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка выборки слоев сборок")
		return
	}
	defer layerRows.Close()

	for layerRows.Next() {
		var layer models.BuildLayer
		if err := layerRows.Scan(
			&layer.ID,
			&layer.BuildID,
			&layer.LayerName,
			&layer.LayerType,
			&layer.ConfigContent,
			&layer.FilePath,
			&layer.SHA256Hash,
			&layer.CreatedAt,
		); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоя сборки")
			return
		}
		if idx, exists := buildIndexByID[layer.BuildID]; exists {
			builds[idx].Layers = append(builds[idx].Layers, layer)
		}
	}

	utils.WriteJSON(w, http.StatusOK, builds)
}

// GetBuildByID godoc
// @Summary Профиль сборки по ID
// @Description Возвращает профиль сборки и его слои
// @Tags builds
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID профиля сборки"
// @Success 200 {object} models.Build
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/builds/{id} [get]
func GetBuildByID(w http.ResponseWriter, r *http.Request) {
	buildID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || buildID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID профиля сборки")
		return
	}

	var b models.Build
	const buildSQL = `
		SELECT id, name, status, COALESCE(build_log, ''), COALESCE(error_message, ''), created_at, updated_at
		FROM builds
		WHERE id = $1
	`
	err = database.DB.QueryRowContext(r.Context(), buildSQL, buildID).Scan(
		&b.ID,
		&b.Name,
		&b.Status,
		&b.BuildLog,
		&b.ErrorMessage,
		&b.CreatedAt,
		&b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Профиль сборки не найден")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения профиля сборки")
		return
	}

	b.Layers = []models.BuildLayer{}
	const layersSQL = `
		SELECT id, build_id, layer_name, layer_type, config_content, file_path, sha256_hash, created_at
		FROM build_layers
		WHERE build_id = $1
		ORDER BY id ASC
	`
	layerRows, err := database.DB.QueryContext(r.Context(), layersSQL, buildID)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоев сборки")
		return
	}
	defer layerRows.Close()

	for layerRows.Next() {
		var layer models.BuildLayer
		if err := layerRows.Scan(
			&layer.ID,
			&layer.BuildID,
			&layer.LayerName,
			&layer.LayerType,
			&layer.ConfigContent,
			&layer.FilePath,
			&layer.SHA256Hash,
			&layer.CreatedAt,
		); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоя сборки")
			return
		}
		b.Layers = append(b.Layers, layer)
	}

	utils.WriteJSON(w, http.StatusOK, b)
}

// CreateBuild godoc
// @Summary Создание профиля сборки
// @Description Создает профиль сборки, сохраняет слои и запускает фоновую сборку через mkosi
// @Tags builds
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body models.BuildUpsertRequest true "Параметры профиля сборки"
// @Success 201 {object} models.Build
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 409 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/builds [post]
func CreateBuild(w http.ResponseWriter, r *http.Request) {
	var req models.BuildUpsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	buildName := strings.TrimSpace(req.Name)
	if buildName == "" {
		utils.WriteError(w, http.StatusBadRequest, "Название профиля сборки не может быть пустым")
		return
	}

	normalizedLayers, err := validateLayerInputs(req.Layers)
	if err != nil {
		utils.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка старта транзакции")
		return
	}
	defer func() { _ = tx.Rollback() }()

	var createdBuild models.Build
	const insertBuildSQL = `
		INSERT INTO builds (name, status, build_log, error_message)
		VALUES ($1, 'building', 'Сборка поставлена в очередь...', '')
		RETURNING id, name, status, build_log, error_message, created_at, updated_at
	`
	err = tx.QueryRowContext(r.Context(), insertBuildSQL, buildName).Scan(
		&createdBuild.ID,
		&createdBuild.Name,
		&createdBuild.Status,
		&createdBuild.BuildLog,
		&createdBuild.ErrorMessage,
		&createdBuild.CreatedAt,
		&createdBuild.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			utils.WriteError(w, http.StatusConflict, "Профиль сборки с таким названием уже существует")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка создания профиля сборки")
		return
	}

	createdBuild.Layers, err = insertBuildLayersTx(r.Context(), tx, createdBuild.ID, normalizedLayers)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения слоев сборки")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка фиксации транзакции")
		return
	}

	if isSkipMkosiEnabled() {
		runStubBuildJob(createdBuild.ID, &createdBuild)
	} else {
		go runMkosiBuildJob(createdBuild.ID, createdBuild.Layers)
	}

	utils.WriteJSON(w, http.StatusCreated, createdBuild)
}

// UpdateBuild godoc
// @Summary Обновление профиля сборки
// @Description Обновляет профиль сборки, перезаписывает слои и перезапускает сборку через mkosi
// @Tags builds
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID профиля сборки"
// @Param request body models.BuildUpsertRequest true "Обновленные параметры сборки"
// @Success 200 {object} models.Build
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 409 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/builds/{id} [put]
func UpdateBuild(w http.ResponseWriter, r *http.Request) {
	buildID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || buildID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID профиля сборки")
		return
	}

	var req models.BuildUpsertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	buildName := strings.TrimSpace(req.Name)
	if buildName == "" {
		utils.WriteError(w, http.StatusBadRequest, "Название профиля сборки не может быть пустым")
		return
	}

	normalizedLayers, err := validateLayerInputs(req.Layers)
	if err != nil {
		utils.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка старта транзакции")
		return
	}
	defer func() { _ = tx.Rollback() }()

	var updatedBuild models.Build
	const updateBuildSQL = `
		UPDATE builds
		SET name = $1, status = 'building', build_log = 'Пересборка поставлена в очередь...', error_message = '', updated_at = CURRENT_TIMESTAMP
		WHERE id = $2
		RETURNING id, name, status, build_log, error_message, created_at, updated_at
	`
	err = tx.QueryRowContext(r.Context(), updateBuildSQL, buildName, buildID).Scan(
		&updatedBuild.ID,
		&updatedBuild.Name,
		&updatedBuild.Status,
		&updatedBuild.BuildLog,
		&updatedBuild.ErrorMessage,
		&updatedBuild.CreatedAt,
		&updatedBuild.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Профиль сборки не найден")
			return
		}
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			utils.WriteError(w, http.StatusConflict, "Профиль сборки с таким названием уже существует")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка обновления профиля сборки")
		return
	}

	if _, err := tx.ExecContext(r.Context(), `DELETE FROM build_layers WHERE build_id = $1`, buildID); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка удаления старых слоев")
		return
	}

	updatedBuild.Layers, err = insertBuildLayersTx(r.Context(), tx, buildID, normalizedLayers)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка сохранения обновленных слоев")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка фиксации транзакции")
		return
	}

	if isSkipMkosiEnabled() {
		runStubBuildJob(updatedBuild.ID, &updatedBuild)
	} else {
		go runMkosiBuildJob(updatedBuild.ID, updatedBuild.Layers)
	}

	utils.WriteJSON(w, http.StatusOK, updatedBuild)
}

// DeleteBuild godoc
// @Summary Удаление профиля сборки
// @Description Удаляет профиль сборки по ID и очищает каталог его артефактов
// @Tags builds
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID профиля сборки"
// @Success 200 {object} utils.MessageResponse
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/builds/{id} [delete]
func DeleteBuild(w http.ResponseWriter, r *http.Request) {
	buildID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || buildID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID профиля сборки")
		return
	}

	result, err := database.DB.ExecContext(r.Context(), `DELETE FROM builds WHERE id = $1`, buildID)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка удаления профиля сборки")
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		utils.WriteError(w, http.StatusNotFound, "Профиль сборки не найден")
		return
	}

	buildArtifactsDir := filepath.Join(getArtifactsBuildsDir(), strconv.Itoa(buildID))
	_ = os.RemoveAll(buildArtifactsDir)

	utils.WriteJSON(w, http.StatusOK, utils.MessageResponse{Message: "Профиль сборки удален"})
}

func validateLayerInputs(inputs []models.BuildLayerInput) ([]models.BuildLayerInput, error) {
	if len(inputs) == 0 {
		return nil, errors.New("необходимо указать хотя бы один слой сборки")
	}

	seenNames := make(map[string]struct{}, len(inputs))
	prepared := make([]models.BuildLayerInput, 0, len(inputs))

	for _, item := range inputs {
		layerName := strings.TrimSpace(item.LayerName)
		layerType := strings.TrimSpace(strings.ToLower(item.LayerType))
		configContent := item.ConfigContent

		if layerName == "" {
			return nil, errors.New("имя слоя не может быть пустым")
		}
		if strings.Contains(layerName, "..") || strings.ContainsAny(layerName, "/\\") || strings.IndexByte(layerName, 0) != -1 || filepath.Base(layerName) != layerName {
			return nil, fmt.Errorf("недопустимые символы или попытка обхода пути в имени слоя '%s'", layerName)
		}
		if layerType != "sysext" && layerType != "confext" && layerType != "uki" {
			return nil, fmt.Errorf("недопустимый тип слоя '%s' (допустимы sysext, confext, uki)", layerType)
		}
		if strings.TrimSpace(configContent) == "" {
			return nil, fmt.Errorf("конфигурация слоя '%s' не может быть пустой", layerName)
		}
		if _, exists := seenNames[layerName]; exists {
			return nil, fmt.Errorf("дублирующееся имя слоя '%s'", layerName)
		}
		seenNames[layerName] = struct{}{}

		prepared = append(prepared, models.BuildLayerInput{
			LayerName:     layerName,
			LayerType:     layerType,
			ConfigContent: configContent,
		})
	}
	return prepared, nil
}

func insertBuildLayersTx(ctx context.Context, tx *sql.Tx, buildID int, inputs []models.BuildLayerInput) ([]models.BuildLayer, error) {
	buildArtifactsDir := filepath.Join(getArtifactsBuildsDir(), strconv.Itoa(buildID))

	valueStrings := make([]string, 0, len(inputs))
	valueArgs := make([]interface{}, 0, len(inputs)*6)
	argIdx := 1

	for _, layer := range inputs {
		expectedFilePath := filepath.Join(buildArtifactsDir, fmt.Sprintf("%s.%s.raw", sanitizeName(layer.LayerName), layer.LayerType))
		valueStrings = append(
			valueStrings,
			fmt.Sprintf("($%d, $%d, $%d, $%d, $%d, $%d)", argIdx, argIdx+1, argIdx+2, argIdx+3, argIdx+4, argIdx+5),
		)
		valueArgs = append(
			valueArgs,
			buildID,
			layer.LayerName,
			layer.LayerType,
			layer.ConfigContent,
			expectedFilePath,
			"",
		)
		argIdx += 6
	}

	batchInsertLayersSQL := fmt.Sprintf(`
		INSERT INTO build_layers (build_id, layer_name, layer_type, config_content, file_path, sha256_hash)
		VALUES %s
		RETURNING id, build_id, layer_name, layer_type, config_content, file_path, sha256_hash, created_at
	`, strings.Join(valueStrings, ", "))

	layerRows, err := tx.QueryContext(ctx, batchInsertLayersSQL, valueArgs...)
	if err != nil {
		return nil, err
	}
	defer layerRows.Close()

	layers := make([]models.BuildLayer, 0, len(inputs))
	for layerRows.Next() {
		var l models.BuildLayer
		if err := layerRows.Scan(
			&l.ID,
			&l.BuildID,
			&l.LayerName,
			&l.LayerType,
			&l.ConfigContent,
			&l.FilePath,
			&l.SHA256Hash,
			&l.CreatedAt,
		); err != nil {
			return nil, err
		}
		layers = append(layers, l)
	}
	return layers, nil
}

// Быстрая заглушка сборки для тестов (SKIP_MKOSI=true): создает тестовый файл-артефакт, вычисляет SHA-256 и переводит сборку в ready
func runStubBuildJob(buildID int, buildEntity *models.Build) {
	outputBuildDir := filepath.Join(getArtifactsBuildsDir(), strconv.Itoa(buildID))
	if err := os.MkdirAll(outputBuildDir, 0o755); err != nil {
		errMsg := fmt.Sprintf("Ошибка создания каталога артефактов %s: %v", outputBuildDir, err)
		buildEntity.Status = "failed"
		buildEntity.ErrorMessage = errMsg
		_, _ = database.DB.ExecContext(context.Background(), `UPDATE builds SET status = 'failed', error_message = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2`, errMsg, buildID)
		return
	}

	var logBuilder strings.Builder
	for i := range buildEntity.Layers {
		layer := &buildEntity.Layers[i]
		safeLayerName := sanitizeName(layer.LayerName)
		artifactFileName := fmt.Sprintf("%s.%s.raw", safeLayerName, layer.LayerType)
		artifactPath := filepath.Join(outputBuildDir, artifactFileName)

		stubPayload := fmt.Sprintf("# SKIP_MKOSI stub artifact\nbuild_id=%d\nlayer=%s\ntype=%s\n%s\n", buildID, layer.LayerName, layer.LayerType, layer.ConfigContent)
		if err := os.WriteFile(artifactPath, []byte(stubPayload), 0o644); err != nil {
			errMsg := fmt.Sprintf("Ошибка записи тестового артефакта %s: %v", artifactPath, err)
			buildEntity.Status = "failed"
			buildEntity.ErrorMessage = errMsg
			_, _ = database.DB.ExecContext(context.Background(), `UPDATE builds SET status = 'failed', error_message = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2`, errMsg, buildID)
			return
		}

		checksum, err := hashFileSHA256(artifactPath)
		if err != nil {
			errMsg := fmt.Sprintf("Ошибка расчета SHA-256 для %s: %v", artifactPath, err)
			buildEntity.Status = "failed"
			buildEntity.ErrorMessage = errMsg
			_, _ = database.DB.ExecContext(context.Background(), `UPDATE builds SET status = 'failed', error_message = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2`, errMsg, buildID)
			return
		}

		layer.FilePath = artifactPath
		layer.SHA256Hash = checksum
		_, _ = database.DB.ExecContext(context.Background(), `UPDATE build_layers SET file_path = $1, sha256_hash = $2 WHERE id = $3`, artifactPath, checksum, layer.ID)
		fmt.Fprintf(&logBuilder, "[build #%d][%s] SKIP_MKOSI=true: создан артефакт %s (SHA-256: %s)\n", buildID, layer.LayerName, artifactPath, checksum)
	}

	buildEntity.Status = "ready"
	buildEntity.BuildLog = logBuilder.String()
	buildEntity.ErrorMessage = ""
	_, _ = database.DB.ExecContext(
		context.Background(),
		`UPDATE builds SET status = 'ready', build_log = $1, error_message = '', updated_at = CURRENT_TIMESTAMP WHERE id = $2`,
		buildEntity.BuildLog,
		buildID,
	)
}

// Фоновая сборка слоев через mkosi с раздельными каталогами sources и workspaces
func runMkosiBuildJob(buildID int, layers []models.BuildLayer) {
	baseDir := getDataDir()
	outputBuildDir := filepath.Join(getArtifactsBuildsDir(), strconv.Itoa(buildID))
	sourcesRoot := filepath.Join(baseDir, "sources")
	workspacesRoot := filepath.Join(baseDir, "workspaces")
	packageCacheDir := filepath.Join(baseDir, "cache", "mkosi")
	tmpDir := filepath.Join(baseDir, "tmp")

	_ = os.MkdirAll(outputBuildDir, 0o755)
	_ = os.MkdirAll(sourcesRoot, 0o755)
	_ = os.MkdirAll(workspacesRoot, 0o755)
	_ = os.MkdirAll(packageCacheDir, 0o755)
	_ = os.MkdirAll(tmpDir, 0o755)

	var logBuffer safeLogBuffer

	for _, layer := range layers {
		safeLayerName := sanitizeName(layer.LayerName)
		jobFolder := fmt.Sprintf("build-%d-%s", buildID, safeLayerName)

		sourceDir := filepath.Join(sourcesRoot, jobFolder)
		workspaceDir := filepath.Join(workspacesRoot, jobFolder)

		_ = os.RemoveAll(sourceDir)
		_ = os.RemoveAll(workspaceDir)

		if err := os.MkdirAll(sourceDir, 0o755); err != nil {
			failBuildJob(buildID, &logBuffer, fmt.Sprintf("Не удалось создать каталог исходников %s: %v", sourceDir, err))
			return
		}
		if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
			_ = os.RemoveAll(sourceDir)
			failBuildJob(buildID, &logBuffer, fmt.Sprintf("Не удалось создать рабочий каталог %s: %v", workspaceDir, err))
			return
		}

		confPath := filepath.Join(sourceDir, "mkosi.conf")
		if err := os.WriteFile(confPath, []byte(layer.ConfigContent), 0o644); err != nil {
			_ = os.RemoveAll(sourceDir)
			_ = os.RemoveAll(workspaceDir)
			failBuildJob(buildID, &logBuffer, fmt.Sprintf("Не удалось записать mkosi.conf для слоя %s: %v", layer.LayerName, err))
			return
		}

		artifactFileName := fmt.Sprintf("%s.%s.raw", safeLayerName, layer.LayerType)
		expectedArtifactPath := filepath.Join(outputBuildDir, artifactFileName)
		_ = os.RemoveAll(expectedArtifactPath)

		prefix := fmt.Sprintf("[build #%d][%s] ", buildID, layer.LayerName)
		stdoutPrefixWriter := newPrefixLineWriter(os.Stdout, prefix)
		stderrPrefixWriter := newPrefixLineWriter(os.Stderr, prefix)

		stdoutMulti := io.MultiWriter(stdoutPrefixWriter, &logBuffer)
		stderrMulti := io.MultiWriter(stderrPrefixWriter, &logBuffer)

		_, _ = fmt.Fprintf(stdoutMulti, "Запуск mkosi (конфиг: %s, workspace: %s)\n", sourceDir, workspaceDir)

		mkosiArgs := buildMkosiCommandArgs(sourceDir, workspaceDir, outputBuildDir, artifactFileName, packageCacheDir)
		cmd := exec.Command("mkosi", mkosiArgs...)
		cmd.Env = append(os.Environ(), "TMPDIR="+tmpDir)
		cmd.Stdout = stdoutMulti
		cmd.Stderr = stderrMulti

		runErr := cmd.Run()
		stdoutPrefixWriter.Flush()
		stderrPrefixWriter.Flush()

		// Очищаем рабочее дерево после завершения сборки слоя
		_ = os.RemoveAll(workspaceDir)

		if runErr != nil {
			failBuildJob(buildID, &logBuffer, fmt.Sprintf("Ошибка выполнения mkosi для слоя %s: %v", layer.LayerName, runErr))
			return
		}

		resolvedPath, checksum, hashErr := resolveAndHashBuiltArtifact(outputBuildDir, artifactFileName)
		if hashErr != nil {
			failBuildJob(buildID, &logBuffer, fmt.Sprintf("Ошибка расчета контрольной суммы слоя %s: %v", layer.LayerName, hashErr))
			return
		}

		_, _ = fmt.Fprintf(stdoutMulti, "Слой %s собран: %s (контрольная сумма: %s)\n", layer.LayerName, resolvedPath, checksum)
		stdoutPrefixWriter.Flush()

		_, dbErr := database.DB.ExecContext(
			context.Background(),
			`UPDATE build_layers SET file_path = $1, sha256_hash = $2 WHERE id = $3`,
			resolvedPath,
			checksum,
			layer.ID,
		)
		if dbErr != nil {
			failBuildJob(buildID, &logBuffer, fmt.Sprintf("Ошибка сохранения контрольной суммы слоя %s в БД: %v", layer.LayerName, dbErr))
			return
		}
	}

	_, _ = database.DB.ExecContext(
		context.Background(),
		`UPDATE builds SET status = 'ready', build_log = $1, error_message = '', updated_at = CURRENT_TIMESTAMP WHERE id = $2`,
		logBuffer.String(),
		buildID,
	)
}

func failBuildJob(buildID int, logBuffer *safeLogBuffer, errMsg string) {
	_, _ = fmt.Fprintf(os.Stderr, "[build #%d] ОШИБКА: %s\n", buildID, errMsg)
	_, _ = database.DB.ExecContext(
		context.Background(),
		`UPDATE builds SET status = 'failed', build_log = $1, error_message = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $3`,
		logBuffer.String(),
		errMsg,
		buildID,
	)
}

func resolveAndHashBuiltArtifact(outputBuildDir string, expectedName string) (string, string, error) {
	directPath := filepath.Join(outputBuildDir, expectedName)
	if info, err := os.Stat(directPath); err == nil {
		if !info.IsDir() {
			sum, err := hashFileSHA256(directPath)
			return directPath, sum, err
		}
		sum, err := hashDirectorySHA256(directPath)
		return directPath, sum, err
	}

	entries, err := os.ReadDir(outputBuildDir)
	if err != nil {
		return "", "", err
	}

	prefix := strings.TrimSuffix(expectedName, ".raw")
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, prefix) {
			candidatePath := filepath.Join(outputBuildDir, name)
			if entry.IsDir() {
				sum, err := hashDirectorySHA256(candidatePath)
				return candidatePath, sum, err
			}
			sum, err := hashFileSHA256(candidatePath)
			return candidatePath, sum, err
		}
	}

	return "", "", fmt.Errorf("результирующий артефакт %s не найден в %s", expectedName, outputBuildDir)
}

func hashFileSHA256(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func hashDirectorySHA256(dirPath string) (string, error) {
	hasher := sha256.New()
	filesList := []string{}

	err := filepath.WalkDir(dirPath, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			filesList = append(filesList, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	sort.Strings(filesList)
	for _, filePath := range filesList {
		relPath, _ := filepath.Rel(dirPath, filePath)
		_, _ = io.WriteString(hasher, relPath+"\n")
		if d, err := os.Lstat(filePath); err == nil && d.Mode().IsRegular() {
			f, err := os.Open(filePath)
			if err == nil {
				_, _ = io.Copy(hasher, f)
				_ = f.Close()
			}
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func buildMkosiCommandArgs(sourceDir, workspaceDir, outputBuildDir, artifactFileName, packageCacheDir string) []string {
	args := []string{
		"--directory", sourceDir,
		"--workspace-dir=" + workspaceDir,
		"--output-dir=" + outputBuildDir,
		"--output=" + artifactFileName,
		"--package-cache-dir=" + packageCacheDir,
	}

	// Отключаем режим cache-only и принудительно обновляем метаданные репозиториев при сборке
	helpBytes, _ := exec.Command("mkosi", "--help").CombinedOutput()
	helpText := string(helpBytes)

	if strings.Contains(helpText, "--cache-only") {
		args = append(args, "--cache-only=never")
	} else if strings.Contains(helpText, "--cacheonly") {
		args = append(args, "--cacheonly=never")
	}

	if strings.Contains(helpText, "--refresh") {
		args = append(args, "--refresh")
	}

	if strings.Contains(helpText, "--with-network") {
		args = append(args, "--with-network=yes")
	}

	args = append(args, "--force", "build")
	return args
}

func sanitizeName(raw string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_")
	return replacer.Replace(strings.TrimSpace(raw))
}
