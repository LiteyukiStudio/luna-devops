package aiapi

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

var aiIntegerConfigBounds = map[string][2]int{
	"ai.runtime.provider_timeout_seconds": {1, 900},
	"ai.runtime.max_request_retries":      {0, 10},
	"ai.runtime.run_timeout_seconds":      {30, 7200},
	"ai.runtime.agent_concurrent_runs":    {1, 100},
	"ai.quota.user_concurrent_runs":       {1, 100},
}

func containsAIConfig[T any](values map[string]T) bool {
	for key := range values {
		if strings.HasPrefix(key, "ai.") {
			return true
		}
	}
	return false
}

func validateAIConfigInputTypes(values map[string]any, definitionForKey func(string) *ConfigDefinition) error {
	for key, value := range values {
		if !strings.HasPrefix(key, "ai.") {
			continue
		}
		definition := definitionForKey(key)
		if definition == nil {
			continue
		}
		switch definition.Type {
		case "boolean":
			switch typed := value.(type) {
			case bool:
			case string:
				if !isBooleanConfigValue(typed) {
					return fmt.Errorf("%s must be a boolean", key)
				}
			default:
				return fmt.Errorf("%s must be a boolean", key)
			}
		case "string", "secret", "select":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("%s must be a string", key)
			}
		}
	}
	return nil
}

// validateAIConfigValues validates only the keys present in values so editing
// an unrelated field never fails because of another stored setting.
func (h *Handler) validateAIConfigValues(values map[string]string) error {
	if raw, submitted := values["ai.provider.base_url"]; submitted {
		raw = strings.TrimSpace(raw)
		if raw != "" {
			if !isValidAIConfigHTTPURL(raw) {
				return fmt.Errorf("ai.provider.base_url must be an HTTP(S) URL without user info, query, or fragment")
			}
		}
	}
	if enabled, submitted := values["ai.web.proxy_enabled"]; submitted && configBool(enabled) {
		pool := strings.TrimSpace(values["ai.web.proxy_pool"])
		if pool == "" {
			pool = h.host.ConfigValues([]string{"ai.web.proxy_pool"})["ai.web.proxy_pool"]
		}
		if pool != "true" {
			return fmt.Errorf("ai.web.proxy_pool is required when the proxy pool is enabled")
		}
	}
	for _, key := range []string{
		"ai.observability.prometheus_url",
		"ai.observability.loki_url",
		"ai.observability.tempo_url",
	} {
		raw, submitted := values[key]
		if !submitted {
			// Only enforce presence when observability is being enabled in this submission.
			if enabled, ok := values["ai.observability.enabled"]; ok && configBool(enabled) {
				stored := strings.TrimSpace(h.host.ConfigValues([]string{key})[key])
				if stored == "" {
					return fmt.Errorf("%s is required when Agent observability is enabled", key)
				}
			}
			continue
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			if configBool(h.host.ConfigValues([]string{"ai.observability.enabled"})["ai.observability.enabled"]) || configBool(values["ai.observability.enabled"]) {
				return fmt.Errorf("%s is required when Agent observability is enabled", key)
			}
			continue
		}
		if !isValidAIConfigHTTPURL(raw) {
			return fmt.Errorf("%s must be an HTTP(S) URL without user info, query, or fragment", key)
		}
	}
	for key, bounds := range aiIntegerConfigBounds {
		raw, submitted := values[key]
		if !submitted {
			continue
		}
		number, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || number < bounds[0] || number > bounds[1] {
			return fmt.Errorf("%s must be between %d and %d", key, bounds[0], bounds[1])
		}
	}
	if mode, submitted := values["ai.access.mode"]; submitted {
		mode = strings.TrimSpace(mode)
		if mode != "all_authenticated" && mode != "admins" {
			return fmt.Errorf("ai.access.mode must be all_authenticated or admins")
		}
	}
	return nil
}

func isValidAIConfigHTTPURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.User == nil && parsed.Hostname() != "" && parsed.RawQuery == "" && parsed.Fragment == ""
}
