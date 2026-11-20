package handlers

import (
	"testing"

	"workstation-lifecycle-api/models"
)

func TestNormalizeMAC(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"00:1A:2B:3C:4D:5E", "00:1a:2b:3c:4d:5e"},
		{"00-1A-2B-3C-4D-5E", "00:1a:2b:3c:4d:5e"},
		{"  aa:bb:cc:dd:ee:ff  ", "aa:bb:cc:dd:ee:ff"},
		{"invalid", ""},
	}

	for _, tc := range cases {
		actual := NormalizeMAC(tc.input)
		if actual != tc.expected {
			t.Errorf("NormalizeMAC(%q) = %q, ожидалось %q", tc.input, actual, tc.expected)
		}
	}
}

func TestEvaluateCompliance(t *testing.T) {
	expected := map[string]string{
		"10-base":   "aaaa1111",
		"20-office": "bbbb2222",
	}

	t.Run("полное совпадение с эталоном", func(t *testing.T) {
		reported := []models.TelemetryLayerInput{
			{LayerName: "10-base", LayerType: "sysext", SHA256Hash: "AAAA1111"},
			{LayerName: "20-office", LayerType: "confext", SHA256Hash: "bbbb2222"},
		}
		ok, text := evaluateCompliance(reported, expected)
		if !ok {
			t.Fatalf("ожидалось соответствие эталону, получено отклонение: %s", text)
		}
	})

	t.Run("несовпадение хеша слоя", func(t *testing.T) {
		reported := []models.TelemetryLayerInput{
			{LayerName: "10-base", LayerType: "sysext", SHA256Hash: "aaaa1111"},
			{LayerName: "20-office", LayerType: "confext", SHA256Hash: "deadbeef"},
		}
		ok, _ := evaluateCompliance(reported, expected)
		if ok {
			t.Fatalf("ожидалось обнаружение отклонения при несовпадении хеша")
		}
	})

	t.Run("отсутствует обязательный слой", func(t *testing.T) {
		reported := []models.TelemetryLayerInput{
			{LayerName: "10-base", LayerType: "sysext", SHA256Hash: "aaaa1111"},
		}
		ok, _ := evaluateCompliance(reported, expected)
		if ok {
			t.Fatalf("ожидалось обнаружение отклонения при отсутствии слоя")
		}
	})
}

func TestValidateLayerInputs(t *testing.T) {
	_, err := validateLayerInputs(nil)
	if err == nil {
		t.Fatal("ожидалась ошибка при пустом списке слоев")
	}

	_, err = validateLayerInputs([]models.BuildLayerInput{
		{LayerName: "10-bad", LayerType: "unknown", ConfigContent: "[Content]\nPackages=htop"},
	})
	if err == nil {
		t.Fatal("ожидалась ошибка при недопустимом типе слоя")
	}

	valid, err := validateLayerInputs([]models.BuildLayerInput{
		{LayerName: "10-base", LayerType: "sysext", ConfigContent: "[Content]\nPackages=htop"},
	})
	if err != nil || len(valid) != 1 {
		t.Fatalf("неожиданная ошибка валидации: %v", err)
	}
}
