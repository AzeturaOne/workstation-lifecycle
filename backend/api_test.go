package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"workstation-lifecycle-api/models"
)

func TestPositive_APILifecycle(t *testing.T) {
	baseURL := getTestBaseURL(t)

	var (
		adminToken   string
		createdBuild models.Build
		expectedHash string
		testMAC      string
		targetWS     *models.Workstation
	)

	t.Cleanup(func() {
		if adminToken == "" {
			return
		}
		if targetWS != nil {
			sendAndLogRequest(t, "Очистка: удаление тестовой рабочей станции", http.MethodDelete, fmt.Sprintf("%s/api/v1/workstations/%d", baseURL, targetWS.ID), adminToken, nil, http.StatusOK, "тестовая рабочая станция удалена")
		}
		if createdBuild.ID > 0 {
			sendAndLogRequest(t, "Очистка: удаление тестовой сборки", http.MethodDelete, fmt.Sprintf("%s/api/v1/builds/%d", baseURL, createdBuild.ID), adminToken, nil, http.StatusOK, "тестовая сборка удалена")
		}
	})

	t.Run("Login_Admin", func(t *testing.T) {
		adminToken = loginAsAdmin(t, baseURL)
	})

	t.Run("Create_And_Get_Build", func(t *testing.T) {
		buildRaw := sendAndLogRequest(
			t,
			"Создание нового профиля сборки в режиме SKIP_MKOSI=true",
			http.MethodPost,
			baseURL+"/api/v1/builds",
			adminToken,
			models.BuildUpsertRequest{
				Name: fmt.Sprintf("pos-build-%d", time.Now().UnixNano()),
				Layers: []models.BuildLayerInput{
					{
						LayerName:     "10-test-tools",
						LayerType:     "sysext",
						ConfigContent: "[Distribution]\nDistribution=fedora\nRelease=41\n[Content]\nPackages=tmux\n",
					},
				},
			},
			http.StatusCreated,
			"сборка создана в статусе ready с вычисленным SHA-256",
		)

		if err := json.Unmarshal(buildRaw, &createdBuild); err != nil {
			t.Fatalf("ошибка разбора созданной сборки: %v", err)
		}
		if createdBuild.Status != "ready" || len(createdBuild.Layers) != 1 || createdBuild.Layers[0].SHA256Hash == "" {
			t.Fatalf("ожидалась готовая сборка со слоем и SHA-256, получено: %+v", createdBuild)
		}
		expectedHash = createdBuild.Layers[0].SHA256Hash

		sendAndLogRequest(
			t,
			"Получение карточки созданной сборки по ID",
			http.MethodGet,
			fmt.Sprintf("%s/api/v1/builds/%d", baseURL, createdBuild.ID),
			adminToken,
			nil,
			http.StatusOK,
			"возвращена созданная сборка со слоями",
		)
	})

	t.Run("Register_And_Assign_Workstation", func(t *testing.T) {
		testMAC = fmt.Sprintf("aa:bb:cc:%02x:%02x:%02x", time.Now().Second(), time.Now().Minute(), time.Now().Nanosecond()%250)

		ipxeRaw := sendAndLogRequest(
			t,
			"Авторегистрация рабочей станции через запрос iPXE-скрипта",
			http.MethodGet,
			baseURL+"/api/v1/ipxe/"+testMAC,
			"",
			nil,
			http.StatusOK,
			"возвращен скрипт #!ipxe",
		)
		if !strings.HasPrefix(string(ipxeRaw), "#!ipxe") {
			t.Fatalf("ожидался скрипт #!ipxe, получено: %s", string(ipxeRaw))
		}

		wsListRaw := sendAndLogRequest(
			t,
			"Поиск зарегистрированной рабочей станции в реестре",
			http.MethodGet,
			baseURL+"/api/v1/workstations",
			adminToken,
			nil,
			http.StatusOK,
			"станция присутствует в списке",
		)
		var workstations []models.Workstation
		if err := json.Unmarshal(wsListRaw, &workstations); err != nil {
			t.Fatalf("ошибка разбора списка рабочих станций: %v", err)
		}
		for i := range workstations {
			if workstations[i].MACAddress == testMAC {
				targetWS = &workstations[i]
				break
			}
		}
		if targetWS == nil {
			t.Fatalf("станция с MAC %s не найдена в реестре", testMAC)
		}

		sendAndLogRequest(
			t,
			"Закрепление созданной сборки за рабочей станцией",
			http.MethodPut,
			fmt.Sprintf("%s/api/v1/workstations/%d/assign", baseURL, targetWS.ID),
			adminToken,
			models.AssignWorkstationRequest{
				Hostname:      "ws-positive-test",
				BuildID:       createdBuild.ID,
				SendWakeOnLan: false,
			},
			http.StatusOK,
			"сборка привязана к рабочей станции",
		)

		manRaw := sendAndLogRequest(
			t,
			"Получение JSON-манифеста слоев для рабочей станции",
			http.MethodGet,
			baseURL+"/api/v1/manifest/"+testMAC,
			"",
			nil,
			http.StatusOK,
			"манифест содержит слой и эталонный SHA-256",
		)
		var manifest models.WorkstationManifest
		if err := json.Unmarshal(manRaw, &manifest); err != nil {
			t.Fatalf("ошибка разбора манифеста: %v", err)
		}
		if manifest.BuildID != createdBuild.ID || len(manifest.Layers) != 1 || manifest.Layers[0].SHA256Hash != expectedHash {
			t.Fatalf("манифест не соответствует ожидаемой сборке: %+v", manifest)
		}
	})

	t.Run("Telemetry_Compliant", func(t *testing.T) {
		okRaw := sendAndLogRequest(
			t,
			"Отправка телеметрии с эталонным SHA-256 хешем",
			http.MethodPost,
			baseURL+"/api/v1/telemetry/report",
			"",
			models.TelemetryReportRequest{
				MACAddress: testMAC,
				Layers: []models.TelemetryLayerInput{
					{LayerName: "10-test-tools", LayerType: "sysext", SHA256Hash: expectedHash},
				},
			},
			http.StatusOK,
			"is_compliant: true",
		)
		var stateOK models.WorkstationState
		if err := json.Unmarshal(okRaw, &stateOK); err != nil || !stateOK.IsCompliant {
			t.Fatalf("ожидалось is_compliant=true, получено: %s (err=%v)", string(okRaw), err)
		}
	})

	t.Run("Admin_Full_Access", func(t *testing.T) {
		sendAndLogRequest(
			t,
			"Полный доступ роли admin к рабочей станции",
			http.MethodGet,
			fmt.Sprintf("%s/api/v1/workstations/%d", baseURL, targetWS.ID),
			adminToken,
			nil,
			http.StatusOK,
			"администратор имеет безусловный доступ ко всем ПК",
		)
	})
}

func TestNegative_APISecurityAndErrors(t *testing.T) {
	baseURL := getTestBaseURL(t)

	var (
		adminToken   string
		createdBuild models.Build
		createdWS    models.Workstation
		createdUser  models.User
	)

	t.Cleanup(func() {
		if adminToken == "" {
			return
		}
		if createdWS.ID > 0 {
			sendAndLogRequest(t, "Очистка: удаление временной рабочей станции", http.MethodDelete, fmt.Sprintf("%s/api/v1/workstations/%d", baseURL, createdWS.ID), adminToken, nil, http.StatusOK, "рабочая станция удалена")
		}
		if createdBuild.ID > 0 {
			sendAndLogRequest(t, "Очистка: удаление временной сборки", http.MethodDelete, fmt.Sprintf("%s/api/v1/builds/%d", baseURL, createdBuild.ID), adminToken, nil, http.StatusOK, "сборка удалена")
		}
		if createdUser.ID > 0 {
			sendAndLogRequest(t, "Очистка: удаление временного пользователя", http.MethodDelete, fmt.Sprintf("%s/api/v1/users/%d", baseURL, createdUser.ID), adminToken, nil, http.StatusOK, "пользователь удален")
		}
	})

	t.Run("Access_Without_Token", func(t *testing.T) {
		sendAndLogRequest(
			t,
			"Запрос защищенного маршрута без Bearer-токена",
			http.MethodGet,
			baseURL+"/api/v1/builds",
			"",
			nil,
			http.StatusUnauthorized,
			"отказ в доступе без токена",
		)
	})

	t.Run("Login_Invalid_Password", func(t *testing.T) {
		sendAndLogRequest(
			t,
			"Попытка входа с неверным паролем администратора",
			http.MethodPost,
			baseURL+"/api/v1/auth/login",
			"",
			models.LoginRequest{Username: "admin", Password: "wrong-password-123"},
			http.StatusUnauthorized,
			"ошибка аутентификации",
		)
	})

	adminToken = loginAsAdmin(t, baseURL)

	t.Run("Create_Invalid_Build", func(t *testing.T) {
		sendAndLogRequest(
			t,
			"Попытка создать сборку с пустым именем",
			http.MethodPost,
			baseURL+"/api/v1/builds",
			adminToken,
			models.BuildUpsertRequest{
				Name: "   ",
				Layers: []models.BuildLayerInput{
					{LayerName: "10-base", LayerType: "sysext", ConfigContent: "[Content]\nPackages=htop"},
				},
			},
			http.StatusBadRequest,
			"ошибка валидации пустого имени сборки",
		)

		sendAndLogRequest(
			t,
			"Попытка создать сборку с недопустимым именем слоя (path traversal)",
			http.MethodPost,
			baseURL+"/api/v1/builds",
			adminToken,
			models.BuildUpsertRequest{
				Name: fmt.Sprintf("bad-layer-build-%d", time.Now().UnixNano()),
				Layers: []models.BuildLayerInput{
					{LayerName: "../../etc/passwd", LayerType: "sysext", ConfigContent: "[Content]\nPackages=htop"},
				},
			},
			http.StatusBadRequest,
			"ошибка валидации небезопасного имени слоя",
		)
	})

	t.Run("Get_NonExistent_Build", func(t *testing.T) {
		sendAndLogRequest(
			t,
			"Запрос несуществующего профиля сборки",
			http.MethodGet,
			baseURL+"/api/v1/builds/999999",
			adminToken,
			nil,
			http.StatusNotFound,
			"профиль сборки не найден",
		)
	})

	t.Run("Telemetry_Hash_Mismatch", func(t *testing.T) {
		buildRaw := sendAndLogRequest(
			t,
			"Подготовка: создание сборки для проверки отклонения телеметрии",
			http.MethodPost,
			baseURL+"/api/v1/builds",
			adminToken,
			models.BuildUpsertRequest{
				Name: fmt.Sprintf("neg-build-%d", time.Now().UnixNano()),
				Layers: []models.BuildLayerInput{
					{LayerName: "10-neg-tools", LayerType: "sysext", ConfigContent: "[Content]\nPackages=vim\n"},
				},
			},
			http.StatusCreated,
			"эталонная сборка создана",
		)
		if err := json.Unmarshal(buildRaw, &createdBuild); err != nil {
			t.Fatalf("ошибка разбора сборки: %v", err)
		}

		negMAC := fmt.Sprintf("cc:dd:ee:%02x:%02x:%02x", time.Now().Second(), time.Now().Minute(), time.Now().Nanosecond()%250)
		wsRaw := sendAndLogRequest(
			t,
			"Подготовка: регистрация рабочей станции с привязкой эталонной сборки",
			http.MethodPost,
			baseURL+"/api/v1/workstations",
			adminToken,
			models.CreateWorkstationRequest{
				MACAddress:    negMAC,
				Hostname:      "ws-negative-test",
				BuildID:       &createdBuild.ID,
				SendWakeOnLan: false,
			},
			http.StatusCreated,
			"рабочая станция создана",
		)
		if err := json.Unmarshal(wsRaw, &createdWS); err != nil {
			t.Fatalf("ошибка разбора рабочей станции: %v", err)
		}

		driftRaw := sendAndLogRequest(
			t,
			"Отправка телеметрии с подмененным SHA-256 хешем",
			http.MethodPost,
			baseURL+"/api/v1/telemetry/report",
			"",
			models.TelemetryReportRequest{
				MACAddress: negMAC,
				Layers: []models.TelemetryLayerInput{
					{LayerName: "10-neg-tools", LayerType: "sysext", SHA256Hash: "0000000000000000000000000000000000000000000000000000000000000000"},
				},
			},
			http.StatusOK,
			"обнаружен дрейф конфигурации (is_compliant: false)",
		)
		var stateDrift models.WorkstationState
		if err := json.Unmarshal(driftRaw, &stateDrift); err != nil || stateDrift.IsCompliant {
			t.Fatalf("ожидалось is_compliant=false, получено: %s (err=%v)", string(driftRaw), err)
		}
	})

	t.Run("User_Forbidden_Workstation", func(t *testing.T) {
		limitedUserName := fmt.Sprintf("neg_user_%d", time.Now().UnixNano())
		userRaw := sendAndLogRequest(
			t,
			"Подготовка: создание пользователя с ролью user и доступом только к ПК #1",
			http.MethodPost,
			baseURL+"/api/v1/users",
			adminToken,
			models.CreateUserRequest{
				Username:       limitedUserName,
				Password:       "userpass123",
				Role:           "user",
				WorkstationIDs: []int{1},
			},
			http.StatusCreated,
			"пользователь создан",
		)
		if err := json.Unmarshal(userRaw, &createdUser); err != nil {
			t.Fatalf("ошибка разбора пользователя: %v", err)
		}

		userLoginRaw := sendAndLogRequest(
			t,
			"Вход под пользователем с ролью user",
			http.MethodPost,
			baseURL+"/api/v1/auth/login",
			"",
			models.LoginRequest{Username: limitedUserName, Password: "userpass123"},
			http.StatusOK,
			"токен пользователя получен",
		)
		var userLogin models.LoginResponse
		if err := json.Unmarshal(userLoginRaw, &userLogin); err != nil || userLogin.Token == "" {
			t.Fatalf("ошибка разбора ответа login пользователя: %v", err)
		}

		sendAndLogRequest(
			t,
			"Попытка пользователя с ролью user обратиться к неразрешенной рабочей станции",
			http.MethodGet,
			fmt.Sprintf("%s/api/v1/workstations/%d", baseURL, createdWS.ID),
			userLogin.Token,
			nil,
			http.StatusForbidden,
			"доступ запрещен для неразрешенной рабочей станции",
		)

		sendAndLogRequest(
			t,
			"Попытка пользователя с ролью user повысить себе роль до admin",
			http.MethodPut,
			fmt.Sprintf("%s/api/v1/users/%d", baseURL, createdUser.ID),
			userLogin.Token,
			models.UpdateUserRequest{
				Username:       createdUser.Username,
				Role:           "admin",
				WorkstationIDs: []int{1},
			},
			http.StatusForbidden,
			"изменение роли доступно только администратору",
		)
	})
}
