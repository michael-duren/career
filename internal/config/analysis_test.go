package config

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestAnalysisConfig(t *testing.T) {
	for _, k := range []string{"APP_ENV", "DATABASE_URL", "AUTH_USERNAME", "JWT_SECRET", "PUBLIC_ORIGIN", "LISTEN_ADDR", "ANTHROPIC_API_KEY", "LEETGRINDER_ANALYSIS_MODEL", "LEETGRINDER_ANALYSIS_DAILY_LIMIT", "NAPKIN_GRADER_MODEL", "NAPKIN_GRADING_DAILY_LIMIT"} {
		t.Setenv(k, "")
	}
	c, err := Load()
	if err != nil || c.AnthropicAPIKey.Reveal() != "" || c.AnalysisModel != "claude-sonnet-5" || c.AnalysisDailyLimit != 50 || c.NapkinGraderModel != "claude-sonnet-5" || c.NapkinGradingDailyLimit != 50 {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	const key = "sk-ant-test-never-print"
	t.Setenv("ANTHROPIC_API_KEY", " "+key+"\n")
	t.Setenv("LEETGRINDER_ANALYSIS_MODEL", "claude-opus-5")
	t.Setenv("LEETGRINDER_ANALYSIS_DAILY_LIMIT", "0")
	if c, err = Load(); err != nil || c.AnthropicAPIKey.Reveal() != key || c.AnalysisModel != "claude-opus-5" || c.AnalysisDailyLimit != 0 {
		t.Fatalf("configured: %+v %v", c, err)
	}
	// The grader follows the analysis model unless it has its own.
	if c.NapkinGraderModel != "claude-opus-5" || c.NapkinGradingDailyLimit != 50 {
		t.Fatalf("grader defaults: %+v", c)
	}
	t.Setenv("NAPKIN_GRADER_MODEL", "claude-haiku-5")
	t.Setenv("NAPKIN_GRADING_DAILY_LIMIT", "7")
	if c, err = Load(); err != nil || c.NapkinGraderModel != "claude-haiku-5" || c.NapkinGradingDailyLimit != 7 {
		t.Fatalf("grader configured: %+v %v", c, err)
	}
	encoded, err := json.Marshal(c.AnthropicAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, printed := range []string{fmt.Sprint(c), fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprint(c.AnthropicAPIKey), string(encoded)} {
		if strings.Contains(printed, key) {
			t.Fatalf("key printed: %s", printed)
		}
	}
	// Every Config field holding the key must be a Secret, so no plain field
	// (string or otherwise) can leak it through JSON or any other encoding.
	v := reflect.ValueOf(c)
	secretType := reflect.TypeFor[Secret]()
	for i := range v.NumField() {
		field := v.Type().Field(i)
		if field.Type == secretType {
			continue
		}
		if strings.Contains(fmt.Sprintf("%v", v.Field(i).Interface()), key) {
			t.Fatalf("Config.%s holds the key but is not a Secret", field.Name)
		}
	}
	for name, value := range map[string]string{"LEETGRINDER_ANALYSIS_DAILY_LIMIT": "-1", "LEETGRINDER_ANALYSIS_MODEL": "claude sonnet", "NAPKIN_GRADING_DAILY_LIMIT": "10001", "NAPKIN_GRADER_MODEL": "claude sonnet"} {
		t.Setenv(name, value)
		if _, err = Load(); err == nil {
			t.Errorf("%s=%q accepted", name, value)
		}
		t.Setenv(name, "")
	}
	t.Setenv("ANTHROPIC_API_KEY", "two words")
	if _, err = Load(); err == nil || strings.Contains(err.Error(), "two words") {
		t.Fatalf("bad key: %v", err)
	}
}
