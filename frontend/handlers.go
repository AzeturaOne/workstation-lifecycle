package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

//go:embed templates/*.html
var embeddedTemplates embed.FS

const sessionCookieName = "asu_session_token"

type FrontendApp struct {
	backend   *BackendClient
	templates *template.Template
}

func NewFrontendApp(backendURL string) (*FrontendApp, error) {
	tmpl, err := template.ParseFS(embeddedTemplates, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("ошибка загрузки шаблонов: %w", err)
	}
	return &FrontendApp{
		backend:   NewBackendClient(backendURL),
		templates: tmpl,
	}, nil
}

func (app *FrontendApp) getTokenFromCookie(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

func (app *FrontendApp) requireSession(w http.ResponseWriter, r *http.Request) (string, bool) {
	token := app.getTokenFromCookie(r)
	if token == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return "", false
	}
	return token, true
}

func buildChrome(title string, activeSection string, r *http.Request) PageChromeViewModel {
	chrome := PageChromeViewModel{
		PageTitle:      title,
		NavBuildsClass: "nav-link",
		NavWSClass:     "nav-link",
		NavUsersClass:  "nav-link",
		BannerClass:    "banner-hidden",
		BannerText:     "",
	}
	switch activeSection {
	case "builds":
		chrome.NavBuildsClass = "nav-link nav-link-active"
	case "workstations":
		chrome.NavWSClass = "nav-link nav-link-active"
	case "users":
		chrome.NavUsersClass = "nav-link nav-link-active"
	}

	if errMsg := strings.TrimSpace(r.URL.Query().Get("error")); errMsg != "" {
		chrome.BannerClass = "banner banner-error"
		chrome.BannerText = errMsg
	} else if noticeMsg := strings.TrimSpace(r.URL.Query().Get("notice")); noticeMsg != "" {
		chrome.BannerClass = "banner banner-success"
		chrome.BannerText = noticeMsg
	}

	return chrome
}

func redirectWithNotice(w http.ResponseWriter, r *http.Request, targetPath string, notice string) {
	sep := "?"
	if strings.Contains(targetPath, "?") {
		sep = "&"
	}
	http.Redirect(w, r, targetPath+sep+"notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func redirectWithError(w http.ResponseWriter, r *http.Request, targetPath string, errText string) {
	sep := "?"
	if strings.Contains(targetPath, "?") {
		sep = "&"
	}
	http.Redirect(w, r, targetPath+sep+"error="+url.QueryEscape(errText), http.StatusSeeOther)
}

func parseSelectedIDs(r *http.Request) []int {
	_ = r.ParseForm()
	rawValues := r.Form["ids"]
	ids := make([]int, 0, len(rawValues))
	for _, raw := range rawValues {
		if id, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

// ============================================================================
// Аутентификация (/login, /logout)
// ============================================================================

func (app *FrontendApp) HandleIndex(w http.ResponseWriter, r *http.Request) {
	if app.getTokenFromCookie(r) == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/builds", http.StatusSeeOther)
}

func (app *FrontendApp) HandleLoginPage(w http.ResponseWriter, r *http.Request) {
	bannerClass := "banner-hidden"
	bannerText := ""
	if errMsg := strings.TrimSpace(r.URL.Query().Get("error")); errMsg != "" {
		bannerClass = "banner banner-error"
		bannerText = errMsg
	}

	vm := LoginPageViewModel{
		PageTitle:   "Вход в систему — АСУ жизненным циклом рабочих станций",
		BannerClass: bannerClass,
		BannerText:  bannerText,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "login.html", vm)
}

func (app *FrontendApp) HandleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/login", "Ошибка чтения формы входа")
		return
	}

	reqDTO := loginRequestDTO{
		Username: strings.TrimSpace(r.FormValue("username")),
		Password: r.FormValue("password"),
	}

	var loginResp loginResponseDTO
	_, err := app.backend.DoJSON(http.MethodPost, "/api/v1/auth/login", "", reqDTO, &loginResp)
	if err != nil {
		redirectWithError(w, r, "/login", err.Error())
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    loginResp.Token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	http.Redirect(w, r, "/builds", http.StatusSeeOther)
}

func (app *FrontendApp) HandleLogout(w http.ResponseWriter, r *http.Request) {
	token := app.getTokenFromCookie(r)
	if token != "" {
		_, _ = app.backend.DoJSON(http.MethodPost, "/api/v1/auth/logout", token, nil, nil)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ============================================================================
// Сборки: список (/builds), просмотр (/builds/{id}), создание и редактирование
// ============================================================================

func (app *FrontendApp) HandleBuildsList(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	var buildsDTO []buildDTO
	statusCode, err := app.backend.DoJSON(http.MethodGet, "/api/v1/builds", token, nil, &buildsDTO)
	if statusCode == http.StatusUnauthorized {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	chrome := buildChrome("Профили сборок", "builds", r)
	if err != nil {
		chrome.BannerClass = "banner banner-error"
		chrome.BannerText = err.Error()
	}

	rows := make([]BuildListRowViewModel, 0, len(buildsDTO))
	for _, b := range buildsDTO {
		statusCSS := "badge badge-ok"
		if b.Status != "ready" {
			statusCSS = "badge badge-warn"
		}
		rows = append(rows, BuildListRowViewModel{
			ID:            b.ID,
			Name:          b.Name,
			Status:        b.Status,
			StatusCSS:     statusCSS,
			LayersCount:   len(b.Layers),
			UpdatedAtText: b.UpdatedAt.Format("2006-01-02 15:04"),
			ViewLink:      fmt.Sprintf("/builds/%d", b.ID),
		})
	}

	vm := BuildsListPageViewModel{
		Chrome: chrome,
		Builds: rows,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "builds_list.html", vm)
}

func (app *FrontendApp) HandleBuildsActionEdit(w http.ResponseWriter, r *http.Request) {
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/builds", "Отметьте галочкой сборку для редактирования")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/builds/%d/edit", ids[0]), http.StatusSeeOther)
}

func (app *FrontendApp) HandleBuildsActionDelete(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/builds", "Отметьте галочкой хотя бы одну сборку для удаления")
		return
	}

	for _, id := range ids {
		path := fmt.Sprintf("/api/v1/builds/%d", id)
		if _, err := app.backend.DoJSON(http.MethodDelete, path, token, nil, nil); err != nil {
			redirectWithError(w, r, "/builds", err.Error())
			return
		}
	}
	redirectWithNotice(w, r, "/builds", fmt.Sprintf("Удалено профилей сборок: %d", len(ids)))
}

func (app *FrontendApp) HandleBuildDetail(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	buildID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || buildID <= 0 {
		redirectWithError(w, r, "/builds", "Некорректный идентификатор сборки")
		return
	}

	var b buildDTO
	statusCode, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/builds/%d", buildID), token, nil, &b)
	if statusCode == http.StatusUnauthorized {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err != nil {
		redirectWithError(w, r, "/builds", err.Error())
		return
	}

	statusCSS := "badge badge-ok"
	if b.Status != "ready" {
		statusCSS = "badge badge-warn"
	}

	layers := make([]LayerDetailViewModel, 0, len(b.Layers))
	for _, l := range b.Layers {
		typeCSS := "badge badge-info"
		if l.LayerType == "confext" {
			typeCSS = "badge badge-neutral"
		}
		layers = append(layers, LayerDetailViewModel{
			LayerName:     l.LayerName,
			LayerType:     l.LayerType,
			TypeBadgeCSS:  typeCSS,
			ConfigContent: l.ConfigContent,
			FilePath:      l.FilePath,
			Checksum:      l.SHA256Hash,
		})
	}

	vm := BuildDetailPageViewModel{
		Chrome:        buildChrome("Профиль сборки: "+b.Name, "builds", r),
		ID:            b.ID,
		Name:          b.Name,
		Status:        b.Status,
		StatusCSS:     statusCSS,
		BuildLog:      b.BuildLog,
		ErrorMessage:  b.ErrorMessage,
		CreatedAtText: b.CreatedAt.Format("2006-01-02 15:04:05"),
		UpdatedAtText: b.UpdatedAt.Format("2006-01-02 15:04:05"),
		EditLink:      fmt.Sprintf("/builds/%d/edit", b.ID),
		Layers:        layers,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "build_detail.html", vm)
}

func (app *FrontendApp) HandleBuildNewPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := app.requireSession(w, r); !ok {
		return
	}

	vm := BuildFormPageViewModel{
		Chrome:            buildChrome("Создание профиля сборки", "builds", r),
		FormTitle:         "Создание профиля сборки",
		FormAction:        "/builds/save",
		BuildID:           0,
		BuildName:         "",
		LayerName:         "",
		TypeSysextSelect:  "selected",
		TypeConfextSelect: "",
		ConfigContent:     "",
		ExtraLayerName:    "",
		ExtraSysextSelect: "",
		ExtraConfSelect:   "selected",
		ExtraConfig:       "",
		CancelLink:        "/builds",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "build_form.html", vm)
}

func (app *FrontendApp) HandleBuildEditPage(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	buildID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || buildID <= 0 {
		redirectWithError(w, r, "/builds", "Некорректный идентификатор сборки")
		return
	}

	var b buildDTO
	if _, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/builds/%d", buildID), token, nil, &b); err != nil {
		redirectWithError(w, r, "/builds", err.Error())
		return
	}

	vm := BuildFormPageViewModel{
		Chrome:            buildChrome("Редактирование профиля сборки", "builds", r),
		FormTitle:         fmt.Sprintf("Редактирование сборки #%d (%s)", b.ID, b.Name),
		FormAction:        "/builds/save",
		BuildID:           b.ID,
		BuildName:         b.Name,
		TypeSysextSelect:  "selected",
		TypeConfextSelect: "",
		ExtraSysextSelect: "",
		ExtraConfSelect:   "selected",
		CancelLink:        fmt.Sprintf("/builds/%d", b.ID),
	}

	if len(b.Layers) > 0 {
		first := b.Layers[0]
		vm.LayerName = first.LayerName
		vm.ConfigContent = first.ConfigContent
		if first.LayerType == "confext" {
			vm.TypeSysextSelect = ""
			vm.TypeConfextSelect = "selected"
		}
	}
	if len(b.Layers) > 1 {
		second := b.Layers[1]
		vm.ExtraLayerName = second.LayerName
		vm.ExtraConfig = second.ConfigContent
		if second.LayerType == "sysext" {
			vm.ExtraSysextSelect = "selected"
			vm.ExtraConfSelect = ""
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "build_form.html", vm)
}

func (app *FrontendApp) HandleBuildSave(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/builds", "Ошибка чтения формы сборки")
		return
	}

	buildID, _ := strconv.Atoi(r.FormValue("build_id"))
	buildName := strings.TrimSpace(r.FormValue("name"))
	layerName := strings.TrimSpace(r.FormValue("layer_name"))
	layerType := strings.TrimSpace(r.FormValue("layer_type"))
	configContent := r.FormValue("config_content")

	payload := buildUpsertRequestDTO{
		Name: buildName,
		Layers: []buildLayerInputDTO{
			{
				LayerName:     layerName,
				LayerType:     layerType,
				ConfigContent: configContent,
			},
		},
	}

	extraName := strings.TrimSpace(r.FormValue("extra_layer_name"))
	extraType := strings.TrimSpace(r.FormValue("extra_layer_type"))
	extraConfig := strings.TrimSpace(r.FormValue("extra_config_content"))
	if extraName != "" && extraConfig != "" {
		payload.Layers = append(payload.Layers, buildLayerInputDTO{
			LayerName:     extraName,
			LayerType:     extraType,
			ConfigContent: extraConfig,
		})
	}

	if buildID > 0 {
		var updated buildDTO
		if _, err := app.backend.DoJSON(http.MethodPut, fmt.Sprintf("/api/v1/builds/%d", buildID), token, payload, &updated); err != nil {
			redirectWithError(w, r, fmt.Sprintf("/builds/%d/edit", buildID), err.Error())
			return
		}
		redirectWithNotice(w, r, fmt.Sprintf("/builds/%d", buildID), "Профиль сборки обновлен")
		return
	}

	var created buildDTO
	if _, err := app.backend.DoJSON(http.MethodPost, "/api/v1/builds", token, payload, &created); err != nil {
		redirectWithError(w, r, "/builds/new", err.Error())
		return
	}
	redirectWithNotice(w, r, fmt.Sprintf("/builds/%d", created.ID), "Профиль сборки создан")
}

// ============================================================================
// Рабочие станции: список (/workstations), карточка (/workstations/{id}), формы
// ============================================================================

func (app *FrontendApp) HandleWorkstationsList(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	var workstationsDTO []workstationDTO
	statusCode, err := app.backend.DoJSON(http.MethodGet, "/api/v1/workstations", token, nil, &workstationsDTO)
	if statusCode == http.StatusUnauthorized {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	var buildsDTO []buildDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/builds", token, nil, &buildsDTO)

	var statesDTO []workstationStateDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/telemetry/workstations", token, nil, &statesDTO)

	buildNameByID := make(map[int]string, len(buildsDTO))
	buildOptions := make([]BuildOptionViewModel, 0, len(buildsDTO))
	for _, b := range buildsDTO {
		buildNameByID[b.ID] = b.Name
		buildOptions = append(buildOptions, BuildOptionViewModel{
			ID:   b.ID,
			Name: b.Name,
		})
	}

	stateByMAC := make(map[string]workstationStateDTO, len(statesDTO))
	for _, s := range statesDTO {
		stateByMAC[strings.ToLower(strings.TrimSpace(s.MACAddress))] = s
	}

	chrome := buildChrome("Рабочие станции", "workstations", r)
	if err != nil {
		chrome.BannerClass = "banner banner-error"
		chrome.BannerText = err.Error()
	}

	rows := make([]WorkstationListRowViewModel, 0, len(workstationsDTO))
	for _, ws := range workstationsDTO {
		assignedLabel := "Не назначена"
		if ws.BuildID != nil {
			if bName, exists := buildNameByID[*ws.BuildID]; exists {
				assignedLabel = bName
			} else {
				assignedLabel = fmt.Sprintf("Сборка #%d", *ws.BuildID)
			}
		}

		depCSS := "badge badge-info"
		if ws.DeploymentStatus == "registered" {
			depCSS = "badge badge-neutral"
		}

		compLabel := "Нет данных"
		compCSS := "badge badge-neutral"
		if st, exists := stateByMAC[strings.ToLower(strings.TrimSpace(ws.MACAddress))]; exists {
			if st.IsCompliant {
				compLabel = "Соответствует эталону"
				compCSS = "badge badge-ok"
			} else {
				compLabel = "Обнаружено отклонение"
				compCSS = "badge badge-drift"
			}
		}

		rows = append(rows, WorkstationListRowViewModel{
			ID:                 ws.ID,
			MACAddress:         ws.MACAddress,
			Hostname:           ws.Hostname,
			AssignedBuildLabel: assignedLabel,
			DeploymentStatus:   ws.DeploymentStatus,
			DeploymentCSS:      depCSS,
			ComplianceLabel:    compLabel,
			ComplianceCSS:      compCSS,
			UpdatedAtText:      ws.UpdatedAt.Format("2006-01-02 15:04"),
			ViewLink:           fmt.Sprintf("/workstations/%d", ws.ID),
		})
	}

	vm := WorkstationsListPageViewModel{
		Chrome:       chrome,
		Workstations: rows,
		BuildOptions: buildOptions,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "workstations_list.html", vm)
}

func (app *FrontendApp) HandleWorkstationsActionEdit(w http.ResponseWriter, r *http.Request) {
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/workstations", "Отметьте галочкой рабочую станцию для изменения")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/workstations/%d/edit", ids[0]), http.StatusSeeOther)
}

func (app *FrontendApp) HandleWorkstationsActionDelete(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/workstations", "Отметьте галочкой рабочие станции для удаления")
		return
	}

	for _, id := range ids {
		path := fmt.Sprintf("/api/v1/workstations/%d", id)
		if _, err := app.backend.DoJSON(http.MethodDelete, path, token, nil, nil); err != nil {
			redirectWithError(w, r, "/workstations", err.Error())
			return
		}
	}
	redirectWithNotice(w, r, "/workstations", fmt.Sprintf("Удалено рабочих станций: %d", len(ids)))
}

func (app *FrontendApp) HandleWorkstationsActionAssign(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/workstations", "Отметьте галочкой рабочие станции для закрепления сборки")
		return
	}

	buildID, _ := strconv.Atoi(r.FormValue("target_build_id"))
	if buildID <= 0 {
		redirectWithError(w, r, "/workstations", "Выберите профиль сборки из выпадающего списка на панели инструментов")
		return
	}

	for _, id := range ids {
		payload := assignWorkstationRequestDTO{
			Hostname:      "",
			BuildID:       buildID,
			SendWakeOnLan: false,
		}
		path := fmt.Sprintf("/api/v1/workstations/%d/assign", id)
		if _, err := app.backend.DoJSON(http.MethodPut, path, token, payload, nil); err != nil {
			redirectWithError(w, r, "/workstations", err.Error())
			return
		}
	}
	redirectWithNotice(w, r, "/workstations", fmt.Sprintf("Профиль сборки назначен выбранным рабочим станциям (%d шт.)", len(ids)))
}

func (app *FrontendApp) HandleWorkstationsActionWake(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/workstations", "Отметьте галочкой рабочие станции для пробуждения")
		return
	}

	targetBuildID, _ := strconv.Atoi(r.FormValue("target_build_id"))

	for _, id := range ids {
		var ws workstationDTO
		if _, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/workstations/%d", id), token, nil, &ws); err != nil {
			redirectWithError(w, r, "/workstations", err.Error())
			return
		}
		buildID := targetBuildID
		if ws.BuildID != nil && *ws.BuildID > 0 {
			buildID = *ws.BuildID
		}
		if buildID <= 0 {
			redirectWithError(w, r, "/workstations", fmt.Sprintf("Для рабочей станции %s сначала выберите профиль сборки", ws.Hostname))
			return
		}
		payload := assignWorkstationRequestDTO{
			Hostname:      ws.Hostname,
			BuildID:       buildID,
			SendWakeOnLan: true,
		}
		if _, err := app.backend.DoJSON(http.MethodPut, fmt.Sprintf("/api/v1/workstations/%d/assign", id), token, payload, nil); err != nil {
			redirectWithError(w, r, "/workstations", err.Error())
			return
		}
	}
	redirectWithNotice(w, r, "/workstations", fmt.Sprintf("Сигнал пробуждения отправлен выбранным рабочим станциям (%d шт.)", len(ids)))
}

func (app *FrontendApp) HandleWorkstationDetail(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	wsID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || wsID <= 0 {
		redirectWithError(w, r, "/workstations", "Некорректный идентификатор рабочей станции")
		return
	}

	var ws workstationDTO
	statusCode, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/workstations/%d", wsID), token, nil, &ws)
	if statusCode == http.StatusUnauthorized {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err != nil {
		redirectWithError(w, r, "/workstations", err.Error())
		return
	}

	var assignedBuild buildDTO
	assignedBuildLabel := "Не назначена"
	if ws.BuildID != nil && *ws.BuildID > 0 {
		if _, bErr := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/builds/%d", *ws.BuildID), token, nil, &assignedBuild); bErr == nil {
			assignedBuildLabel = assignedBuild.Name
		} else {
			assignedBuildLabel = fmt.Sprintf("Сборка #%d", *ws.BuildID)
		}
	}

	// Получаем iPXE-скрипт и JSON-манифест
	_, ipxeScript, _ := app.backend.DoRawText("/api/v1/ipxe/"+url.PathEscape(ws.MACAddress), token)
	_, rawManifest, manErr := app.backend.DoRawText("/api/v1/manifest/"+url.PathEscape(ws.MACAddress), token)
	manifestText := "Профиль сборки еще не назначен"
	if manErr == nil && strings.TrimSpace(rawManifest) != "" {
		var pretty map[string]interface{}
		if json.Unmarshal([]byte(rawManifest), &pretty) == nil {
			formatted, _ := json.MarshalIndent(pretty, "", "  ")
			manifestText = string(formatted)
		} else {
			manifestText = rawManifest
		}
	}

	// Получаем данные телеметрии для этой рабочей станции
	var stateDTO workstationStateDTO
	stateCode, _ := app.backend.DoJSON(http.MethodGet, "/api/v1/telemetry/workstations/"+url.PathEscape(ws.MACAddress), token, nil, &stateDTO)

	compLabel := "Отчеты еще не поступали"
	compBadge := "badge badge-neutral"
	telemetryStatus := "Ожидание первого отчета от агента рабочей станции"
	lastHeartbeat := "—"

	reportedByName := make(map[string]reportedLayerDTO)
	if stateCode == http.StatusOK && stateDTO.MACAddress != "" {
		telemetryStatus = stateDTO.StatusText
		lastHeartbeat = stateDTO.LastHeartbeatAt.Format("2006-01-02 15:04:05")
		if stateDTO.IsCompliant {
			compLabel = "Соответствует эталону"
			compBadge = "badge badge-ok"
		} else {
			compLabel = "Обнаружено отклонение"
			compBadge = "badge badge-drift"
		}
		for _, rl := range stateDTO.ReportedLayers {
			reportedByName[rl.LayerName] = rl
		}
	}

	// Формируем таблицу послойного сравнения (эталон vs фактическое состояние на ПК)
	comparisons := make([]LayerComparisonRowViewModel, 0)
	seenLayerNames := make(map[string]bool)

	sampleLayerName := "10-devtools"
	sampleLayerType := "sysext"
	sampleChecksum := ""

	for idx, expected := range assignedBuild.Layers {
		if idx == 0 {
			sampleLayerName = expected.LayerName
			sampleLayerType = expected.LayerType
			sampleChecksum = expected.SHA256Hash
		}
		seenLayerNames[expected.LayerName] = true
		rep, exists := reportedByName[expected.LayerName]
		if !exists {
			comparisons = append(comparisons, LayerComparisonRowViewModel{
				LayerName:        expected.LayerName,
				LayerType:        expected.LayerType,
				ExpectedChecksum: expected.SHA256Hash,
				ActualChecksum:   "Не получен",
				SyncStatusLabel:  "Отсутствует на рабочей станции",
				SyncStatusCSS:    "badge badge-drift",
			})
			continue
		}
		if strings.EqualFold(rep.SHA256Hash, expected.SHA256Hash) {
			comparisons = append(comparisons, LayerComparisonRowViewModel{
				LayerName:        expected.LayerName,
				LayerType:        expected.LayerType,
				ExpectedChecksum: expected.SHA256Hash,
				ActualChecksum:   rep.SHA256Hash,
				SyncStatusLabel:  "Слой обновлен (совпадает)",
				SyncStatusCSS:    "badge badge-ok",
			})
		} else {
			comparisons = append(comparisons, LayerComparisonRowViewModel{
				LayerName:        expected.LayerName,
				LayerType:        expected.LayerType,
				ExpectedChecksum: expected.SHA256Hash,
				ActualChecksum:   rep.SHA256Hash,
				SyncStatusLabel:  "Контрольная сумма не совпадает",
				SyncStatusCSS:    "badge badge-drift",
			})
		}
	}

	for _, rep := range stateDTO.ReportedLayers {
		if !seenLayerNames[rep.LayerName] {
			comparisons = append(comparisons, LayerComparisonRowViewModel{
				LayerName:        rep.LayerName,
				LayerType:        rep.LayerType,
				ExpectedChecksum: "Отсутствует в сборке",
				ActualChecksum:   rep.SHA256Hash,
				SyncStatusLabel:  "Незарегистрированный слой",
				SyncStatusCSS:    "badge badge-warn",
			})
		}
	}

	wolLabel := "Не отправлялся"
	wolBadge := "badge badge-neutral"
	if ws.WakeOnLanSent {
		wolLabel = "Отправлен"
		wolBadge = "badge badge-info"
	}

	depBadge := "badge badge-info"
	if ws.DeploymentStatus == "registered" {
		depBadge = "badge badge-neutral"
	}

	vm := WorkstationDetailPageViewModel{
		Chrome:              buildChrome("Рабочая станция: "+ws.Hostname, "workstations", r),
		ID:                  ws.ID,
		Hostname:            ws.Hostname,
		MACAddress:          ws.MACAddress,
		AssignedBuildLabel:  assignedBuildLabel,
		DeploymentStatus:    ws.DeploymentStatus,
		DeploymentBadgeCSS:  depBadge,
		WakeOnLanLabel:      wolLabel,
		WakeOnLanBadgeCSS:   wolBadge,
		ComplianceLabel:     compLabel,
		ComplianceBadgeCSS:  compBadge,
		TelemetryStatusText: telemetryStatus,
		LastHeartbeatText:   lastHeartbeat,
		RegisteredAtText:    ws.RegisteredAt.Format("2006-01-02 15:04:05"),
		UpdatedAtText:       ws.UpdatedAt.Format("2006-01-02 15:04:05"),
		EditLink:            fmt.Sprintf("/workstations/%d/edit", ws.ID),
		IPXEScript:          ipxeScript,
		ManifestJSON:        manifestText,
		LayerComparisons:    comparisons,
		SampleLayerName:     sampleLayerName,
		SampleLayerType:     sampleLayerType,
		SampleChecksum:      sampleChecksum,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "workstation_detail.html", vm)
}

func (app *FrontendApp) HandleWorkstationTelemetrySubmit(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	wsID, _ := strconv.Atoi(r.PathValue("id"))
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, fmt.Sprintf("/workstations/%d", wsID), "Ошибка чтения формы отчета")
		return
	}

	macAddress := strings.TrimSpace(r.FormValue("mac_address"))
	layerName := strings.TrimSpace(r.FormValue("layer_name"))
	layerType := strings.TrimSpace(r.FormValue("layer_type"))
	checksum := strings.TrimSpace(r.FormValue("checksum"))

	layers := []telemetryLayerInputDTO{}
	if layerName != "" {
		layers = append(layers, telemetryLayerInputDTO{
			LayerName:  layerName,
			LayerType:  layerType,
			SHA256Hash: checksum,
		})
	}

	extraName := strings.TrimSpace(r.FormValue("extra_layer_name"))
	extraType := strings.TrimSpace(r.FormValue("extra_layer_type"))
	extraChecksum := strings.TrimSpace(r.FormValue("extra_checksum"))
	if extraName != "" {
		layers = append(layers, telemetryLayerInputDTO{
			LayerName:  extraName,
			LayerType:  extraType,
			SHA256Hash: extraChecksum,
		})
	}

	payload := telemetryReportRequestDTO{
		MACAddress: macAddress,
		Layers:     layers,
	}

	if _, err := app.backend.DoJSON(http.MethodPost, "/api/v1/telemetry/report", token, payload, nil); err != nil {
		redirectWithError(w, r, fmt.Sprintf("/workstations/%d", wsID), err.Error())
		return
	}

	redirectWithNotice(w, r, fmt.Sprintf("/workstations/%d", wsID), "Отчет агента принят, сверка контрольных сумм выполнена")
}

func (app *FrontendApp) HandleWorkstationNewPage(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	var buildsDTO []buildDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/builds", token, nil, &buildsDTO)

	options := make([]BuildOptionViewModel, 0, len(buildsDTO))
	for _, b := range buildsDTO {
		options = append(options, BuildOptionViewModel{
			ID:   b.ID,
			Name: b.Name,
		})
	}

	vm := WorkstationFormPageViewModel{
		Chrome:         buildChrome("Регистрация рабочей станции", "workstations", r),
		FormTitle:      "Регистрация новой рабочей станции",
		FormAction:     "/workstations/save",
		WorkstationID:  0,
		MACAddress:     "",
		MACReadonly:    "",
		Hostname:       "",
		BuildOptions:   options,
		WakeOnLanCheck: "",
		CancelLink:     "/workstations",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "workstation_form.html", vm)
}

func (app *FrontendApp) HandleWorkstationEditPage(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	wsID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || wsID <= 0 {
		redirectWithError(w, r, "/workstations", "Некорректный идентификатор рабочей станции")
		return
	}

	var ws workstationDTO
	if _, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/workstations/%d", wsID), token, nil, &ws); err != nil {
		redirectWithError(w, r, "/workstations", err.Error())
		return
	}

	var buildsDTO []buildDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/builds", token, nil, &buildsDTO)

	selectedBuildID := 0
	if ws.BuildID != nil {
		selectedBuildID = *ws.BuildID
	}

	options := make([]BuildOptionViewModel, 0, len(buildsDTO))
	for _, b := range buildsDTO {
		sel := ""
		if b.ID == selectedBuildID {
			sel = "selected"
		}
		options = append(options, BuildOptionViewModel{
			ID:           b.ID,
			Name:         b.Name,
			SelectedAttr: sel,
		})
	}

	wolCheck := ""
	if ws.WakeOnLanSent {
		wolCheck = "checked"
	}

	vm := WorkstationFormPageViewModel{
		Chrome:         buildChrome("Изменение рабочей станции", "workstations", r),
		FormTitle:      fmt.Sprintf("Настройка рабочей станции #%d (%s)", ws.ID, ws.Hostname),
		FormAction:     "/workstations/save",
		WorkstationID:  ws.ID,
		MACAddress:     ws.MACAddress,
		MACReadonly:    "readonly",
		Hostname:       ws.Hostname,
		BuildOptions:   options,
		WakeOnLanCheck: wolCheck,
		CancelLink:     fmt.Sprintf("/workstations/%d", ws.ID),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "workstation_form.html", vm)
}

func (app *FrontendApp) HandleWorkstationSave(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/workstations", "Ошибка чтения формы рабочей станции")
		return
	}

	wsID, _ := strconv.Atoi(r.FormValue("workstation_id"))
	macAddress := strings.TrimSpace(r.FormValue("mac_address"))
	hostname := strings.TrimSpace(r.FormValue("hostname"))
	buildID, _ := strconv.Atoi(r.FormValue("build_id"))
	sendWoL := r.FormValue("send_wake_on_lan") == "on" || r.FormValue("send_wake_on_lan") == "true"

	if wsID > 0 {
		payload := assignWorkstationRequestDTO{
			Hostname:      hostname,
			BuildID:       buildID,
			SendWakeOnLan: sendWoL,
		}
		if _, err := app.backend.DoJSON(http.MethodPut, fmt.Sprintf("/api/v1/workstations/%d/assign", wsID), token, payload, nil); err != nil {
			redirectWithError(w, r, fmt.Sprintf("/workstations/%d/edit", wsID), err.Error())
			return
		}
		redirectWithNotice(w, r, fmt.Sprintf("/workstations/%d", wsID), "Параметры рабочей станции обновлены")
		return
	}

	var buildIDPtr *int
	if buildID > 0 {
		buildIDPtr = &buildID
	}
	createPayload := createWorkstationRequestDTO{
		MACAddress:    macAddress,
		Hostname:      hostname,
		BuildID:       buildIDPtr,
		SendWakeOnLan: sendWoL,
	}
	var created workstationDTO
	if _, err := app.backend.DoJSON(http.MethodPost, "/api/v1/workstations", token, createPayload, &created); err != nil {
		redirectWithError(w, r, "/workstations/new", err.Error())
		return
	}
	redirectWithNotice(w, r, fmt.Sprintf("/workstations/%d", created.ID), "Рабочая станция зарегистрирована")
}

// ============================================================================
// Пользователи: список (/users), карточка (/users/{id}), создание и изменение
// ============================================================================

func (app *FrontendApp) HandleUsersList(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	var usersDTO []userDTO
	statusCode, err := app.backend.DoJSON(http.MethodGet, "/api/v1/users", token, nil, &usersDTO)
	if statusCode == http.StatusUnauthorized {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	chrome := buildChrome("Пользователи", "users", r)
	if err != nil {
		chrome.BannerClass = "banner banner-error"
		chrome.BannerText = err.Error()
	}

	rows := make([]UserListRowViewModel, 0, len(usersDTO))
	for _, u := range usersDTO {
		roleCSS := "badge badge-info"
		if u.Role == "admin" {
			roleCSS = "badge badge-ok"
		}
		rows = append(rows, UserListRowViewModel{
			ID:                u.ID,
			Username:          u.Username,
			Role:              u.Role,
			RoleBadgeCSS:      roleCSS,
			WorkstationsCount: len(u.WorkstationIDs),
			CreatedAtText:     u.CreatedAt.Format("2006-01-02 15:04"),
			ViewLink:          fmt.Sprintf("/users/%d", u.ID),
		})
	}

	vm := UsersListPageViewModel{
		Chrome: chrome,
		Users:  rows,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "users_list.html", vm)
}

func (app *FrontendApp) HandleUsersActionEdit(w http.ResponseWriter, r *http.Request) {
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/users", "Отметьте галочкой пользователя для редактирования")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/users/%d/edit", ids[0]), http.StatusSeeOther)
}

func (app *FrontendApp) HandleUsersActionDelete(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	ids := parseSelectedIDs(r)
	if len(ids) == 0 {
		redirectWithError(w, r, "/users", "Отметьте галочкой пользователей для удаления")
		return
	}

	for _, id := range ids {
		path := fmt.Sprintf("/api/v1/users/%d", id)
		if _, err := app.backend.DoJSON(http.MethodDelete, path, token, nil, nil); err != nil {
			redirectWithError(w, r, "/users", err.Error())
			return
		}
	}
	redirectWithNotice(w, r, "/users", fmt.Sprintf("Удалено пользователей: %d", len(ids)))
}

func (app *FrontendApp) HandleUserDetail(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	userID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || userID <= 0 {
		redirectWithError(w, r, "/users", "Некорректный идентификатор пользователя")
		return
	}

	var u userDTO
	statusCode, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/users/%d", userID), token, nil, &u)
	if statusCode == http.StatusUnauthorized {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err != nil {
		redirectWithError(w, r, "/users", err.Error())
		return
	}

	var workstationsDTO []workstationDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/workstations", token, nil, &workstationsDTO)
	wsByID := make(map[int]workstationDTO, len(workstationsDTO))
	for _, ws := range workstationsDTO {
		wsByID[ws.ID] = ws
	}

	assignedItems := make([]AssignedWorkstationItemViewModel, 0, len(u.WorkstationIDs))
	for _, wsID := range u.WorkstationIDs {
		if ws, exists := wsByID[wsID]; exists {
			assignedItems = append(assignedItems, AssignedWorkstationItemViewModel{
				ID:         ws.ID,
				Hostname:   ws.Hostname,
				MACAddress: ws.MACAddress,
				ViewLink:   fmt.Sprintf("/workstations/%d", ws.ID),
			})
		} else {
			assignedItems = append(assignedItems, AssignedWorkstationItemViewModel{
				ID:         wsID,
				Hostname:   fmt.Sprintf("Рабочая станция #%d", wsID),
				MACAddress: "—",
				ViewLink:   fmt.Sprintf("/workstations/%d", wsID),
			})
		}
	}

	roleCSS := "badge badge-info"
	if u.Role == "admin" {
		roleCSS = "badge badge-ok"
	}

	vm := UserDetailPageViewModel{
		Chrome:               buildChrome("Пользователь: "+u.Username, "users", r),
		ID:                   u.ID,
		Username:             u.Username,
		Role:                 u.Role,
		RoleBadgeCSS:         roleCSS,
		CreatedAtText:        u.CreatedAt.Format("2006-01-02 15:04:05"),
		EditLink:             fmt.Sprintf("/users/%d/edit", u.ID),
		AssignedWorkstations: assignedItems,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "user_detail.html", vm)
}

func (app *FrontendApp) HandleUserNewPage(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	var workstationsDTO []workstationDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/workstations", token, nil, &workstationsDTO)

	checkboxes := make([]WorkstationCheckboxViewModel, 0, len(workstationsDTO))
	for _, ws := range workstationsDTO {
		checkboxes = append(checkboxes, WorkstationCheckboxViewModel{
			WorkstationID: ws.ID,
			Label:         fmt.Sprintf("#%d %s (%s)", ws.ID, ws.Hostname, ws.MACAddress),
			CheckedAttr:   "",
		})
	}

	vm := UserFormPageViewModel{
		Chrome:                buildChrome("Создание пользователя", "users", r),
		FormTitle:             "Создание нового пользователя",
		FormAction:            "/users/save",
		UserID:                0,
		Username:              "",
		PasswordHint:          "Задайте пароль пользователя",
		PasswordRequiredAttr:  "required",
		RoleOperatorSelect:    "selected",
		RoleAdminSelect:       "",
		WorkstationCheckboxes: checkboxes,
		CancelLink:            "/users",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "user_form.html", vm)
}

func (app *FrontendApp) HandleUserEditPage(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}

	userID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || userID <= 0 {
		redirectWithError(w, r, "/users", "Некорректный идентификатор пользователя")
		return
	}

	var u userDTO
	if _, err := app.backend.DoJSON(http.MethodGet, fmt.Sprintf("/api/v1/users/%d", userID), token, nil, &u); err != nil {
		redirectWithError(w, r, "/users", err.Error())
		return
	}

	var workstationsDTO []workstationDTO
	_, _ = app.backend.DoJSON(http.MethodGet, "/api/v1/workstations", token, nil, &workstationsDTO)

	selectedSet := make(map[int]bool, len(u.WorkstationIDs))
	for _, id := range u.WorkstationIDs {
		selectedSet[id] = true
	}

	checkboxes := make([]WorkstationCheckboxViewModel, 0, len(workstationsDTO))
	for _, ws := range workstationsDTO {
		checked := ""
		if selectedSet[ws.ID] {
			checked = "checked"
		}
		checkboxes = append(checkboxes, WorkstationCheckboxViewModel{
			WorkstationID: ws.ID,
			Label:         fmt.Sprintf("#%d %s (%s)", ws.ID, ws.Hostname, ws.MACAddress),
			CheckedAttr:   checked,
		})
	}

	opSelect := "selected"
	admSelect := ""
	if u.Role == "admin" {
		opSelect = ""
		admSelect = "selected"
	}

	vm := UserFormPageViewModel{
		Chrome:                buildChrome("Редактирование пользователя", "users", r),
		FormTitle:             fmt.Sprintf("Редактирование пользователя #%d (%s)", u.ID, u.Username),
		FormAction:            "/users/save",
		UserID:                u.ID,
		Username:              u.Username,
		PasswordHint:          "Оставьте пустым, чтобы сохранить текущий пароль",
		PasswordRequiredAttr:  "",
		RoleOperatorSelect:    opSelect,
		RoleAdminSelect:       admSelect,
		WorkstationCheckboxes: checkboxes,
		CancelLink:            fmt.Sprintf("/users/%d", u.ID),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = app.templates.ExecuteTemplate(w, "user_form.html", vm)
}

func (app *FrontendApp) HandleUserSave(w http.ResponseWriter, r *http.Request) {
	token, ok := app.requireSession(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/users", "Ошибка чтения формы пользователя")
		return
	}

	userID, _ := strconv.Atoi(r.FormValue("user_id"))
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	role := strings.TrimSpace(r.FormValue("role"))

	rawWSIDs := r.Form["workstation_ids"]
	wsIDs := make([]int, 0, len(rawWSIDs))
	for _, raw := range rawWSIDs {
		if id, err := strconv.Atoi(raw); err == nil && id > 0 {
			wsIDs = append(wsIDs, id)
		}
	}

	payload := upsertUserRequestDTO{
		Username:       username,
		Password:       password,
		Role:           role,
		WorkstationIDs: wsIDs,
	}

	if userID > 0 {
		if _, err := app.backend.DoJSON(http.MethodPut, fmt.Sprintf("/api/v1/users/%d", userID), token, payload, nil); err != nil {
			redirectWithError(w, r, fmt.Sprintf("/users/%d/edit", userID), err.Error())
			return
		}
		redirectWithNotice(w, r, fmt.Sprintf("/users/%d", userID), "Данные пользователя обновлены")
		return
	}

	var created userDTO
	if _, err := app.backend.DoJSON(http.MethodPost, "/api/v1/users", token, payload, &created); err != nil {
		redirectWithError(w, r, "/users/new", err.Error())
		return
	}
	redirectWithNotice(w, r, fmt.Sprintf("/users/%d", created.ID), "Пользователь создан")
}
