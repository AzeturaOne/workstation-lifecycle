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

func TestFullLifecycleEndToEnd(t *testing.T) {
	baseURL := getTestBaseURL(t)

	var (
		adminToken   string
		createdBuild models.Build
		expectedHash string
		testMAC      string
		targetWS     *models.Workstation
		createdUser  models.User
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
		if createdUser.ID > 0 {
			sendAndLogRequest(t, "Очистка: удаление тестового пользователя", http.MethodDelete, fmt.Sprintf("%s/api/v1/users/%d", baseURL, createdUser.ID), adminToken, nil, http.StatusOK, "тестовый пользователь удален")
		}
	})

	t.Run("Auth_And_Security", func(t *testing.T) {
		sendAndLogRequest(
			t,
			"Проверка защиты эндпоинта без Bearer-токена",
			http.MethodGet,
			baseURL+"/api/v1/builds",
			"",
			nil,
			http.StatusUnauthorized,
			"отказ в доступе без токена",
		)

		sendAndLogRequest(
			t,
			"Попытка входа с неверным паролем",
			http.MethodPost,
			baseURL+"/api/v1/auth/login",
			"",
			models.LoginRequest{Username: "admin", Password: "wrong-password-123"},
			http.StatusUnauthorized,
			"ошибка аутентификации",
		)

		adminToken = loginAsAdmin(t, baseURL)
	})

	t.Run("Builds_Lifecycle", func(t *testing.T) {
		buildRaw := sendAndLogRequest(
			t,
			"Создание нового профиля сборки в режиме SKIP_MKOSI=true",
			http.MethodPost,
			baseURL+"/api/v1/builds",
			adminToken,
			models.BuildUpsertRequest{
				Name: fmt.Sprintf("test-build-%d", time.Now().UnixNano()),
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
			"Чтение карточки созданной сборки",
			http.MethodGet,
			fmt.Sprintf("%s/api/v1/builds/%d", baseURL, createdBuild.ID),
			adminToken,
			nil,
			http.StatusOK,
			"возвращена созданная сборка со слоями",
		)
	})

	t.Run("iPXE_And_Manifest", func(t *testing.T) {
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
				Hostname:      "ws-autotest",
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

	t.Run("Telemetry_Compliance", func(t *testing.T) {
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

		driftRaw := sendAndLogRequest(
			t,
			"Отправка телеметрии с подмененным SHA-256 хешем",
			http.MethodPost,
			baseURL+"/api/v1/telemetry/report",
			"",
			models.TelemetryReportRequest{
				MACAddress: testMAC,
				Layers: []models.TelemetryLayerInput{
					{LayerName: "10-test-tools", LayerType: "sysext", SHA256Hash: "0000000000000000000000000000000000000000000000000000000000000000"},
				},
			},
			http.StatusOK,
			"is_compliant: false",
		)
		var stateDrift models.WorkstationState
		if err := json.Unmarshal(driftRaw, &stateDrift); err != nil || stateDrift.IsCompliant {
			t.Fatalf("ожидалось is_compliant=false, получено: %s (err=%v)", string(driftRaw), err)
		}
	})

	t.Run("RBAC_Workstation_Access", func(t *testing.T) {
		limitedUserName := fmt.Sprintf("user_%d", time.Now().UnixNano())
		userRaw := sendAndLogRequest(
			t,
			"Создание пользователя с ролью user и доступом только к ПК #1",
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
			"Запрет доступа роли user к чужой рабочей станции",
			http.MethodGet,
			fmt.Sprintf("%s/api/v1/workstations/%d", baseURL, targetWS.ID),
			userLogin.Token,
			nil,
			http.StatusForbidden,
			"доступ к неразрешенному ПК запрещен",
		)

		sendAndLogRequest(
			t,
			"Полный доступ роли admin к новой рабочей станции",
			http.MethodGet,
			fmt.Sprintf("%s/api/v1/workstations/%d", baseURL, targetWS.ID),
			adminToken,
			nil,
			http.StatusOK,
			"администратор имеет безусловный доступ ко всем ПК",
		)
	})
}
