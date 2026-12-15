package handler

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func t29d1TestInput(t *testing.T) t29d1InBody {
	t.Helper()
	raw, err := json.Marshal(t29d1CatalogBody())
	if err != nil {
		t.Fatal(err)
	}
	var input t29d1InBody
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	return input
}

func TestT29D1CatalogMarksDefaultsAndMissingIntercept(t *testing.T) {
	body := t29d1CatalogBody()
	if body.LoadPct.Value == nil || *body.LoadPct.Value != 85 || body.LoadPct.Source != "seed" || !body.LoadPct.IsDemo {
		t.Fatalf("unexpected load threshold metadata: %+v", body.LoadPct)
	}
	if body.InterceptN0.Value != nil || body.InterceptN0.Source != "missing" || body.InterceptN0.IsDemo {
		t.Fatalf("interception multiplier must remain missing: %+v", body.InterceptN0)
	}
	if len(body.FloodGrades) != 4 || body.FloodGrades[0].Level != 4 || body.FloodGrades[3].Level != 1 {
		t.Fatalf("unexpected flood grade catalog: %+v", body.FloodGrades)
	}
}

func TestT29D1NormalizePreservesMissingAndMarksOperatorValues(t *testing.T) {
	input := t29d1TestInput(t)
	input.InterceptN0 = json.RawMessage("2.5")
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	body, err := t29d1Normalize(input, now)
	if err != nil {
		t.Fatal(err)
	}
	if body.InterceptN0.Value == nil || *body.InterceptN0.Value != 2.5 || body.InterceptN0.Origin != "operator" || body.InterceptN0.Source != "seed" || body.InterceptN0.IsDemo {
		t.Fatalf("unexpected maintained interception multiplier: %+v", body.InterceptN0)
	}
	if body.LoadPct.Source != "seed" || !body.LoadPct.IsDemo || body.LoadPct.Origin != "catalog" {
		t.Fatalf("catalog values should remain marked as seed: %+v", body.LoadPct)
	}

	input.InterceptN0 = json.RawMessage("null")
	body, err = t29d1Normalize(input, now)
	if err != nil {
		t.Fatal(err)
	}
	if body.InterceptN0.Value != nil || body.InterceptN0.Source != "missing" || body.InterceptN0.IsDemo {
		t.Fatalf("blank interception multiplier must remain missing: %+v", body.InterceptN0)
	}
}

func TestT29D1NormalizeRejectsInvalidThresholds(t *testing.T) {
	t.Run("non-monotone flood rain", func(t *testing.T) {
		input := t29d1TestInput(t)
		for i := range input.FloodGrades {
			if input.FloodGrades[i].Level == 4 {
				input.FloodGrades[i].Rain1hMm = json.RawMessage("30")
			}
		}
		_, err := t29d1Normalize(input, time.Now())
		if err == nil || !strings.Contains(err.Error(), "雨强必须") {
			t.Fatalf("expected flood threshold ordering error, got %v", err)
		}
	})

	t.Run("out of range storage rate", func(t *testing.T) {
		input := t29d1TestInput(t)
		input.StorageAvailPct = json.RawMessage("-1")
		_, err := t29d1Normalize(input, time.Now())
		if err == nil || !strings.Contains(err.Error(), "调蓄可用率") {
			t.Fatalf("expected storage rate range error, got %v", err)
		}
	})

	t.Run("invalid interception multiplier", func(t *testing.T) {
		input := t29d1TestInput(t)
		input.InterceptN0 = json.RawMessage("0")
		_, err := t29d1Normalize(input, time.Now())
		if err == nil || !strings.Contains(err.Error(), "截流倍数") {
			t.Fatalf("expected interception multiplier range error, got %v", err)
		}
	})
}
