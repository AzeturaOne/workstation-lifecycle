package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"workstation-lifecycle-api/database"
	"workstation-lifecycle-api/middleware"
	"workstation-lifecycle-api/models"
	"workstation-lifecycle-api/utils"
)

// Отправка UDP Magic Packet (6 x 0xFF + 16 x MAC) на широковещательный адрес
func sendWakeOnLANPacket(macAddress string) error {
	hwAddr, err := net.ParseMAC(macAddress)
	if err != nil {
		return fmt.Errorf("некорректный MAC-адрес %s: %w", macAddress, err)
	}
	if len(hwAddr) != 6 {
		return fmt.Errorf("поддерживаются только 6-байтные MAC-адреса EUI-48")
	}

	var packet [102]byte
	for i := 0; i < 6; i++ {
		packet[i] = 0xFF
	}
	for rep := 0; rep < 16; rep++ {
		copy(packet[6+rep*6:], hwAddr)
	}

	broadcastAddr := strings.TrimSpace(os.Getenv("WOL_BROADCAST_ADDR"))
	if broadcastAddr == "" {
		broadcastAddr = "255.255.255.255:9"
	}

	conn, err := net.Dial("udp4", broadcastAddr)
	if err != nil {
		return fmt.Errorf("ошибка открытия UDP-сокета %s: %w", broadcastAddr, err)
	}
	defer conn.Close()

	if _, err := conn.Write(packet[:]); err != nil {
		return fmt.Errorf("ошибка отправки Magic Packet: %w", err)
	}

	log.Printf("[WoL] Отправлен UDP Magic Packet (102 байта) для MAC %s на %s", macAddress, broadcastAddr)
	return nil
}

// GetWorkstations godoc
// @Summary Список рабочих станций
// @Description Возвращает список всех зарегистрированных рабочих станций
// @Tags deployment
// @Produce json
// @Security BearerAuth
// @Success 200 {array} models.Workstation
// @Failure 401 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/workstations [get]
func GetWorkstations(w http.ResponseWriter, r *http.Request) {
	var rows *sql.Rows
	var err error

	if middleware.IsAdmin(r) {
		const adminSQL = `
			SELECT id, mac_address, hostname, build_id, deployment_status, wake_on_lan_sent, registered_at, updated_at
			FROM workstations
			ORDER BY id ASC
		`
		rows, err = database.DB.QueryContext(r.Context(), adminSQL)
	} else {
		const userSQL = `
			SELECT w.id, w.mac_address, w.hostname, w.build_id, w.deployment_status, w.wake_on_lan_sent, w.registered_at, w.updated_at
			FROM workstations w
			JOIN user_workstation_permissions p ON p.workstation_id = w.id
			WHERE p.user_id = $1
			ORDER BY w.id ASC
		`
		rows, err = database.DB.QueryContext(r.Context(), userSQL, middleware.GetUserID(r))
	}
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка выборки рабочих станций")
		return
	}
	defer rows.Close()

	workstations := []models.Workstation{}
	for rows.Next() {
		var ws models.Workstation
		var buildID sql.NullInt64
		if err := rows.Scan(
			&ws.ID,
			&ws.MACAddress,
			&ws.Hostname,
			&buildID,
			&ws.DeploymentStatus,
			&ws.WakeOnLanSent,
			&ws.RegisteredAt,
			&ws.UpdatedAt,
		); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения рабочей станции")
			return
		}
		if buildID.Valid {
			val := int(buildID.Int64)
			ws.BuildID = &val
		}
		workstations = append(workstations, ws)
	}

	utils.WriteJSON(w, http.StatusOK, workstations)
}

// GetWorkstationByID godoc
// @Summary Карточка рабочей станции по ID
// @Description Возвращает данные рабочей станции по ее идентификатору
// @Tags deployment
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID рабочей станции"
// @Success 200 {object} models.Workstation
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/workstations/{id} [get]
func GetWorkstationByID(w http.ResponseWriter, r *http.Request) {
	workstationID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || workstationID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID рабочей станции")
		return
	}

	allowed, permErr := middleware.CanAccessWorkstation(r.Context(), r, workstationID)
	if permErr != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки прав доступа")
		return
	}
	if !allowed {
		utils.WriteError(w, http.StatusForbidden, "Нет прав доступа к данной рабочей станции")
		return
	}

	var ws models.Workstation
	var buildID sql.NullInt64
	const wsSQL = `
		SELECT id, mac_address, hostname, build_id, deployment_status, wake_on_lan_sent, registered_at, updated_at
		FROM workstations
		WHERE id = $1
	`
	err = database.DB.QueryRowContext(r.Context(), wsSQL, workstationID).Scan(
		&ws.ID,
		&ws.MACAddress,
		&ws.Hostname,
		&buildID,
		&ws.DeploymentStatus,
		&ws.WakeOnLanSent,
		&ws.RegisteredAt,
		&ws.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Рабочая станция не найдена")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения рабочей станции")
		return
	}
	if buildID.Valid {
		val := int(buildID.Int64)
		ws.BuildID = &val
	}

	utils.WriteJSON(w, http.StatusOK, ws)
}

// CreateWorkstation godoc
// @Summary Регистрация рабочей станции
// @Description Добавляет новую рабочую станцию в реестр и при необходимости отправляет Wake-on-LAN
// @Tags deployment
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body models.CreateWorkstationRequest true "Данные рабочей станции"
// @Success 201 {object} models.Workstation
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 409 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/workstations [post]
func CreateWorkstation(w http.ResponseWriter, r *http.Request) {
	var req models.CreateWorkstationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	macAddress := NormalizeMAC(req.MACAddress)
	if macAddress == "" {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный MAC-адрес")
		return
	}

	hostname := strings.TrimSpace(req.Hostname)
	if hostname == "" {
		hostname = "ws-" + strings.ReplaceAll(macAddress, ":", "")
	}

	deploymentStatus := "registered"
	var nullableBuildID interface{}
	if req.BuildID != nil && *req.BuildID > 0 {
		nullableBuildID = *req.BuildID
		deploymentStatus = "assigned"
	}

	wolSent := false
	if req.SendWakeOnLan {
		if err := sendWakeOnLANPacket(macAddress); err != nil {
			log.Printf("[WoL] Ошибка отправки пакета для %s: %v", macAddress, err)
		} else {
			wolSent = true
			deploymentStatus = "wol_dispatched"
		}
	}

	var ws models.Workstation
	var scannedBuildID sql.NullInt64
	const insertSQL = `
		INSERT INTO workstations (mac_address, hostname, build_id, deployment_status, wake_on_lan_sent)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, mac_address, hostname, build_id, deployment_status, wake_on_lan_sent, registered_at, updated_at
	`
	err := database.DB.QueryRowContext(
		r.Context(),
		insertSQL,
		macAddress,
		hostname,
		nullableBuildID,
		deploymentStatus,
		wolSent,
	).Scan(
		&ws.ID,
		&ws.MACAddress,
		&ws.Hostname,
		&scannedBuildID,
		&ws.DeploymentStatus,
		&ws.WakeOnLanSent,
		&ws.RegisteredAt,
		&ws.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			utils.WriteError(w, http.StatusConflict, "Рабочая станция с таким MAC-адресом уже существует")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка создания рабочей станции")
		return
	}
	if scannedBuildID.Valid {
		val := int(scannedBuildID.Int64)
		ws.BuildID = &val
	}

	utils.WriteJSON(w, http.StatusCreated, ws)
}

// AssignWorkstationBuild godoc
// @Summary Назначение сборки рабочей станции
// @Description Закрепляет профиль сборки, обновляет имя хоста и при необходимости отправляет UDP Magic Packet (Wake-on-LAN)
// @Tags deployment
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID рабочей станции"
// @Param request body models.AssignWorkstationRequest true "Параметры назначения сборки"
// @Success 200 {object} models.Workstation
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/workstations/{id}/assign [put]
func AssignWorkstationBuild(w http.ResponseWriter, r *http.Request) {
	workstationID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || workstationID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID рабочей станции")
		return
	}

	allowed, permErr := middleware.CanAccessWorkstation(r.Context(), r, workstationID)
	if permErr != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки прав доступа")
		return
	}
	if !allowed {
		utils.WriteError(w, http.StatusForbidden, "Нет прав доступа к данной рабочей станции")
		return
	}

	var req models.AssignWorkstationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат JSON")
		return
	}

	if req.BuildID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID сборки")
		return
	}

	var existsBuildID int
	if err := database.DB.QueryRowContext(r.Context(), `SELECT id FROM builds WHERE id = $1`, req.BuildID).Scan(&existsBuildID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusBadRequest, "Указанный профиль сборки не существует")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки профиля сборки")
		return
	}

	var currentMAC string
	if err := database.DB.QueryRowContext(r.Context(), `SELECT mac_address FROM workstations WHERE id = $1`, workstationID).Scan(&currentMAC); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Рабочая станция не найдена")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения рабочей станции")
		return
	}

	deploymentStatus := "assigned"
	wolSent := false
	if req.SendWakeOnLan {
		if wolErr := sendWakeOnLANPacket(currentMAC); wolErr != nil {
			log.Printf("[WoL] Ошибка отправки Magic Packet для %s: %v", currentMAC, wolErr)
			deploymentStatus = "wol_failed"
		} else {
			wolSent = true
			deploymentStatus = "wol_dispatched"
		}
	}

	var ws models.Workstation
	var buildID sql.NullInt64
	const updateWSSQL = `
		UPDATE workstations
		SET hostname = CASE WHEN $1 <> '' THEN $1 ELSE hostname END,
		    build_id = $2,
		    deployment_status = $3,
		    wake_on_lan_sent = $4,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $5
		RETURNING id, mac_address, hostname, build_id, deployment_status, wake_on_lan_sent, registered_at, updated_at
	`
	err = database.DB.QueryRowContext(
		r.Context(),
		updateWSSQL,
		strings.TrimSpace(req.Hostname),
		req.BuildID,
		deploymentStatus,
		wolSent,
		workstationID,
	).Scan(
		&ws.ID,
		&ws.MACAddress,
		&ws.Hostname,
		&buildID,
		&ws.DeploymentStatus,
		&ws.WakeOnLanSent,
		&ws.RegisteredAt,
		&ws.UpdatedAt,
	)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка обновления рабочей станции")
		return
	}
	if buildID.Valid {
		val := int(buildID.Int64)
		ws.BuildID = &val
	}

	utils.WriteJSON(w, http.StatusOK, ws)
}

// DeleteWorkstation godoc
// @Summary Удаление рабочей станции
// @Description Удаляет рабочую станцию из реестра по ID
// @Tags deployment
// @Produce json
// @Security BearerAuth
// @Param id path int true "ID рабочей станции"
// @Success 200 {object} utils.MessageResponse
// @Failure 400 {object} utils.ErrorResponse
// @Failure 401 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/workstations/{id} [delete]
func DeleteWorkstation(w http.ResponseWriter, r *http.Request) {
	workstationID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || workstationID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID рабочей станции")
		return
	}

	allowed, permErr := middleware.CanAccessWorkstation(r.Context(), r, workstationID)
	if permErr != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка проверки прав доступа")
		return
	}
	if !allowed {
		utils.WriteError(w, http.StatusForbidden, "Нет прав доступа к данной рабочей станции")
		return
	}

	result, err := database.DB.ExecContext(r.Context(), `DELETE FROM workstations WHERE id = $1`, workstationID)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка удаления рабочей станции")
		return
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		utils.WriteError(w, http.StatusNotFound, "Рабочая станция не найдена")
		return
	}

	utils.WriteJSON(w, http.StatusOK, utils.MessageResponse{Message: "Рабочая станция удалена"})
}

// GetIPXEScript godoc
// @Summary Скрипт сетевой загрузки для рабочей станции
// @Description Автоматически регистрирует новый MAC-адрес и возвращает скрипт #!ipxe со ссылками на артефакты закрепленной сборки
// @Tags deployment
// @Produce plain
// @Param mac path string true "MAC-адрес рабочей станции"
// @Success 200 {string} string "#!ipxe ..."
// @Failure 400 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/ipxe/{mac} [get]
func GetIPXEScript(w http.ResponseWriter, r *http.Request) {
	macAddress := NormalizeMAC(r.PathValue("mac"))
	if macAddress == "" {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат MAC-адреса")
		return
	}

	defaultHostname := "ws-" + strings.ReplaceAll(macAddress, ":", "")
	var ws models.Workstation
	var buildID sql.NullInt64

	const upsertWSSQL = `
		INSERT INTO workstations (mac_address, hostname, deployment_status)
		VALUES ($1, $2, 'registered')
		ON CONFLICT (mac_address) DO UPDATE
		SET updated_at = CURRENT_TIMESTAMP
		RETURNING id, mac_address, hostname, build_id, deployment_status, wake_on_lan_sent, registered_at, updated_at
	`
	err := database.DB.QueryRowContext(r.Context(), upsertWSSQL, macAddress, defaultHostname).Scan(
		&ws.ID,
		&ws.MACAddress,
		&ws.Hostname,
		&buildID,
		&ws.DeploymentStatus,
		&ws.WakeOnLanSent,
		&ws.RegisteredAt,
		&ws.UpdatedAt,
	)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка регистрации рабочей станции")
		return
	}

	baseBootURL := strings.TrimRight(os.Getenv("BASE_BOOT_URL"), "/")
	if baseBootURL == "" {
		baseBootURL = "http://localhost:8080"
	}

	assignedBuildID := 0
	artifacts := []IPXEArtifact{}

	if buildID.Valid && buildID.Int64 > 0 {
		assignedBuildID = int(buildID.Int64)
		const layersQuery = `
			SELECT layer_name, file_path, sha256_hash
			FROM build_layers
			WHERE build_id = $1
			ORDER BY id ASC
		`
		rows, qErr := database.DB.QueryContext(r.Context(), layersQuery, assignedBuildID)
		if qErr == nil {
			defer rows.Close()
			for rows.Next() {
				var layerName, filePath, sha256Hash string
				if rows.Scan(&layerName, &filePath, &sha256Hash) == nil && filePath != "" {
					if info, statErr := os.Stat(filePath); statErr == nil && !info.IsDir() {
						artifacts = append(artifacts, IPXEArtifact{
							LayerName:  layerName,
							FileName:   filepath.Base(filePath),
							SHA256Hash: sha256Hash,
						})
					}
				}
			}
		}
	}

	script := buildIPXEScript(baseBootURL, ws.Hostname, ws.MACAddress, assignedBuildID, artifacts)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

// GetWorkstationManifest godoc
// @Summary Манифест слоев рабочей станции
// @Description Возвращает перечень слоев, ссылки на скачивание артефактов и контрольные суммы сборки
// @Tags deployment
// @Produce json
// @Param mac path string true "MAC-адрес рабочей станции"
// @Success 200 {object} models.WorkstationManifest
// @Failure 400 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Failure 409 {object} utils.ErrorResponse
// @Failure 500 {object} utils.ErrorResponse
// @Router /api/v1/manifest/{mac} [get]
func GetWorkstationManifest(w http.ResponseWriter, r *http.Request) {
	macAddress := NormalizeMAC(r.PathValue("mac"))
	if macAddress == "" {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный формат MAC-адреса")
		return
	}

	var manifest models.WorkstationManifest
	var buildID sql.NullInt64
	var buildName sql.NullString

	const wsQuery = `
		SELECT w.mac_address, w.hostname, w.build_id, b.name
		FROM workstations w
		LEFT JOIN builds b ON b.id = w.build_id
		WHERE w.mac_address = $1
	`
	err := database.DB.QueryRowContext(r.Context(), wsQuery, macAddress).Scan(
		&manifest.MACAddress,
		&manifest.Hostname,
		&buildID,
		&buildName,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.WriteError(w, http.StatusNotFound, "Рабочая станция не найдена")
			return
		}
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения рабочей станции")
		return
	}

	if !buildID.Valid || !buildName.Valid {
		utils.WriteError(w, http.StatusConflict, "За рабочей станцией не закреплен профиль сборки")
		return
	}

	baseBootURL := strings.TrimRight(os.Getenv("BASE_BOOT_URL"), "/")
	if baseBootURL == "" {
		baseBootURL = "http://localhost:8080"
	}

	manifest.BuildID = int(buildID.Int64)
	manifest.BuildName = buildName.String
	manifest.Layers = []models.ManifestLayerItem{}

	const layersQuery = `
		SELECT layer_name, layer_type, file_path, sha256_hash
		FROM build_layers
		WHERE build_id = $1
		ORDER BY id ASC
	`
	rows, err := database.DB.QueryContext(r.Context(), layersQuery, manifest.BuildID)
	if err != nil {
		utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоев сборки")
		return
	}
	defer rows.Close()

	for rows.Next() {
		var item models.ManifestLayerItem
		if err := rows.Scan(&item.LayerName, &item.LayerType, &item.FilePath, &item.SHA256Hash); err != nil {
			utils.WriteError(w, http.StatusInternalServerError, "Ошибка чтения слоя манифеста")
			return
		}
		if item.FilePath != "" {
			fileName := filepath.Base(item.FilePath)
			item.DownloadURL = fmt.Sprintf("%s/api/v1/artifacts/%d/%s", baseBootURL, manifest.BuildID, fileName)
		}
		manifest.Layers = append(manifest.Layers, item)
	}

	utils.WriteJSON(w, http.StatusOK, manifest)
}

// ServeBuildArtifact godoc
// @Summary Скачивание собранного артефакта слоя по HTTP
// @Description Отдает бинарный файл собранного образа слоя из /data/artifacts/builds/{build_id}/{filename} для сетевой загрузки и агента ПК
// @Tags deployment
// @Produce application/octet-stream
// @Param build_id path int true "ID профиля сборки"
// @Param filename path string true "Имя файла артефакта"
// @Success 200 {file} file
// @Failure 400 {object} utils.ErrorResponse
// @Failure 404 {object} utils.ErrorResponse
// @Router /api/v1/artifacts/{build_id}/{filename} [get]
func ServeBuildArtifact(w http.ResponseWriter, r *http.Request) {
	buildID, err := strconv.Atoi(r.PathValue("build_id"))
	if err != nil || buildID <= 0 {
		utils.WriteError(w, http.StatusBadRequest, "Некорректный ID сборки")
		return
	}

	rawFilename := strings.TrimSpace(r.PathValue("filename"))
	cleanFilename := filepath.Base(rawFilename)
	if cleanFilename == "" || cleanFilename == "." || cleanFilename == "/" || cleanFilename != rawFilename {
		utils.WriteError(w, http.StatusBadRequest, "Некорректное имя файла артефакта")
		return
	}

	artifactPath := filepath.Join(getArtifactsBuildsDir(), strconv.Itoa(buildID), cleanFilename)
	info, err := os.Stat(artifactPath)
	if err != nil || info.IsDir() {
		utils.WriteError(w, http.StatusNotFound, "Файл артефакта не найден")
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, artifactPath)
}

type IPXEArtifact struct {
	LayerName  string
	FileName   string
	SHA256Hash string
}

func buildIPXEScript(baseBootURL, hostname, macAddress string, buildID int, artifacts []IPXEArtifact) string {
	trimmedURL := strings.TrimRight(strings.TrimSpace(baseBootURL), "/")
	if trimmedURL == "" {
		trimmedURL = "http://localhost:8080"
	}
	manifestURL := fmt.Sprintf("%s/api/v1/manifest/%s", trimmedURL, macAddress)

	artifactLines := make([]string, 0, len(artifacts))
	layerURLs := make([]string, 0, len(artifacts))
	for _, art := range artifacts {
		artifactURL := fmt.Sprintf("%s/api/v1/artifacts/%d/%s", trimmedURL, buildID, art.FileName)
		layerURLs = append(layerURLs, artifactURL)
		artifactLines = append(
			artifactLines,
			fmt.Sprintf("# Слой %s (SHA-256: %s)\nset layer-%s-url %s", art.LayerName, art.SHA256Hash, sanitizeName(art.LayerName), artifactURL),
		)
	}

	var scriptBuilder strings.Builder
	fmt.Fprintf(&scriptBuilder, "#!ipxe\n")
	fmt.Fprintf(&scriptBuilder, "# АСУ жизненным циклом рабочих станций\n")
	fmt.Fprintf(&scriptBuilder, "# Рабочая станция: %s (MAC: %s, Сборка: %d)\n\n", hostname, macAddress, buildID)
	fmt.Fprintf(&scriptBuilder, "set server-url %s\n", trimmedURL)
	fmt.Fprintf(&scriptBuilder, "set manifest-url %s\n", manifestURL)

	if len(artifactLines) > 0 {
		fmt.Fprintf(&scriptBuilder, "\n# Собранные артефакты слоев закрепленной сборки #%d:\n", buildID)
		for _, line := range artifactLines {
			fmt.Fprintf(&scriptBuilder, "%s\n", line)
		}
	}

	layersParam := ""
	if len(layerURLs) > 0 {
		layersParam = " asu.layers=" + strings.Join(layerURLs, ",")
	}

	fmt.Fprintf(&scriptBuilder, "\nset base-url ${server-url}/artifacts/fedora-layer0\n")
	fmt.Fprintf(
		&scriptBuilder,
		"kernel ${base-url}/vmlinuz initrd=initrd.img root=live:${base-url}/layer0-rootfs.squashfs ro rd.live.image systemd.volatile=overlay hostname=%s asu.manifest_url=${manifest-url}%s\n",
		hostname,
		layersParam,
	)
	fmt.Fprintf(&scriptBuilder, "initrd ${base-url}/initrd.img\n")
	fmt.Fprintf(&scriptBuilder, "boot\n")

	return scriptBuilder.String()
}

func NormalizeMAC(raw string) string {
	cleaned := strings.TrimSpace(strings.ToLower(raw))
	if cleaned == "" {
		return ""
	}
	hwAddr, err := net.ParseMAC(cleaned)
	if err != nil || len(hwAddr) != 6 {
		return ""
	}
	return hwAddr.String()
}
