package config_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wanjiru-noreen/halisi/internal/config"
)

type blueprintEnvVar struct {
	value      string
	hasValue   bool
	sync       string
	fromDBName string
	fromDBProp string
}

type blueprintService struct {
	fields  map[string]string
	disk    map[string]string
	envVars map[string]*blueprintEnvVar
}

type blueprintDatabase struct {
	fields map[string]string
}

func parseAndValidateRenderBlueprint(text string) error {
	if len(strings.TrimSpace(text)) == 0 {
		return fmt.Errorf("render.yaml is empty")
	}

	services := make([]*blueprintService, 0)
	databases := make([]*blueprintDatabase, 0)

	var section string
	var currentSvc *blueprintService
	var currentDB *blueprintDatabase
	var subSection string
	var currentEnv *blueprintEnvVar

	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		raw := scanner.Text()
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 {
			currentSvc = nil
			currentDB = nil
			subSection = ""
			currentEnv = nil
			if trimmed == "services:" {
				section = "services"
			} else if trimmed == "databases:" {
				section = "databases"
			} else {
				section = trimmed
			}
			continue
		}

		if section == "databases" {
			if indent == 2 && strings.HasPrefix(trimmed, "- ") {
				currentDB = &blueprintDatabase{fields: make(map[string]string)}
				databases = append(databases, currentDB)
				kv := strings.TrimPrefix(trimmed, "- ")
				if k, v, ok := strings.Cut(kv, ":"); ok {
					currentDB.fields[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
				continue
			}
			if currentDB != nil {
				if k, v, ok := strings.Cut(trimmed, ":"); ok {
					currentDB.fields[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
			}
			continue
		}

		if section == "services" {
			if indent == 2 && strings.HasPrefix(trimmed, "- ") {
				currentSvc = &blueprintService{
					fields:  make(map[string]string),
					disk:    make(map[string]string),
					envVars: make(map[string]*blueprintEnvVar),
				}
				services = append(services, currentSvc)
				subSection = ""
				currentEnv = nil
				kv := strings.TrimPrefix(trimmed, "- ")
				if k, v, ok := strings.Cut(kv, ":"); ok {
					currentSvc.fields[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
				continue
			}
			if currentSvc == nil {
				continue
			}
			if indent == 4 {
				currentEnv = nil
				if trimmed == "disk:" {
					subSection = "disk"
					continue
				}
				if trimmed == "envVars:" {
					subSection = "envVars"
					continue
				}
				subSection = ""
				if k, v, ok := strings.Cut(trimmed, ":"); ok {
					currentSvc.fields[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
				continue
			}
			if subSection == "disk" {
				if k, v, ok := strings.Cut(trimmed, ":"); ok {
					currentSvc.disk[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
				continue
			}
			if subSection == "envVars" {
				if indent == 6 && strings.HasPrefix(trimmed, "- key:") {
					key := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "- key:")), `"'`)
					currentEnv = &blueprintEnvVar{}
					currentSvc.envVars[key] = currentEnv
					continue
				}
				if currentEnv != nil {
					if trimmed == "fromDatabase:" {
						continue
					}
					if k, v, ok := strings.Cut(trimmed, ":"); ok {
						k = strings.TrimSpace(k)
						v = strings.Trim(strings.TrimSpace(v), `"'`)
						switch k {
						case "value":
							currentEnv.value = v
							currentEnv.hasValue = true
						case "sync":
							currentEnv.sync = v
						case "name":
							currentEnv.fromDBName = v
						case "property":
							currentEnv.fromDBProp = v
						}
					}
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scanner error: %w", err)
	}

	var pg *blueprintDatabase
	for _, db := range databases {
		if db.fields["name"] == "halisi-postgres" {
			pg = db
			break
		}
	}
	if pg == nil {
		return fmt.Errorf("missing halisi-postgres database in databases section")
	}
	for k, want := range map[string]string{
		"databaseName":         "halisi",
		"user":                 "halisi",
		"plan":                 "0.5c-1g",
		"region":               "oregon",
		"postgresMajorVersion": "17",
		"ipAllowList":          "[]",
	} {
		if pg.fields[k] != want {
			return fmt.Errorf("halisi-postgres %s = %q, want %q", k, pg.fields[k], want)
		}
	}

	var web *blueprintService
	for _, svc := range services {
		if svc.fields["name"] == "halisi" {
			web = svc
			break
		}
	}
	if web == nil {
		return fmt.Errorf("missing halisi service in services section")
	}
	for k, want := range map[string]string{
		"type":             "web",
		"runtime":          "go",
		"plan":             "starter",
		"region":           "oregon",
		"branch":           "main",
		"autoDeploy":       "false",
		"preDeployCommand": "./bin/migrate up",
		"startCommand":     "./bin/server",
		"healthCheckPath":  "/health",
	} {
		if web.fields[k] != want {
			return fmt.Errorf("halisi service %s = %q, want %q", k, web.fields[k], want)
		}
	}
	if !strings.Contains(web.fields["buildCommand"], "go build -o bin/server ./cmd/server") || !strings.Contains(web.fields["buildCommand"], "go build -o bin/migrate ./cmd/migrate") {
		return fmt.Errorf("halisi service buildCommand = %q missing server/migrate builds", web.fields["buildCommand"])
	}
	for k, want := range map[string]string{
		"name":      "vendor-documents",
		"mountPath": "/var/data",
		"sizeGB":    "1",
	} {
		if web.disk[k] != want {
			return fmt.Errorf("halisi disk %s = %q, want %q", k, web.disk[k], want)
		}
	}

	if env := web.envVars["APP_ENV"]; env == nil || env.value != "production" {
		return fmt.Errorf("APP_ENV must be set to production")
	}
	if env := web.envVars["VENDOR_DOCUMENT_DIR"]; env == nil || env.value != "/var/data/vendor-documents" {
		return fmt.Errorf("VENDOR_DOCUMENT_DIR must be set to /var/data/vendor-documents")
	}
	if env := web.envVars["PGSSLMODE"]; env == nil || env.value != "require" {
		return fmt.Errorf("PGSSLMODE must be set to require")
	}
	dbEnv := web.envVars["DATABASE_URL"]
	if dbEnv == nil || dbEnv.hasValue || dbEnv.fromDBName != "halisi-postgres" || dbEnv.fromDBProp != "connectionString" {
		return fmt.Errorf("DATABASE_URL must reference halisi-postgres connectionString without a hardcoded value")
	}

	secretKeys := []string{
		"PUBLIC_BASE_URL",
		"SMTP_HOST",
		"SMTP_FROM",
		"SMTP_USERNAME",
		"SMTP_PASSWORD",
		"GOOGLE_CLIENT_ID",
		"GOOGLE_CLIENT_SECRET",
		"MPESA_ENV",
		"MPESA_CONSUMER_KEY",
		"MPESA_CONSUMER_SECRET",
		"MPESA_SHORT_CODE",
		"MPESA_PASSKEY",
		"MPESA_TRANSACTION_TYPE",
	}
	for _, secret := range secretKeys {
		env := web.envVars[secret]
		if env == nil {
			return fmt.Errorf("secret key %q is missing from halisi envVars", secret)
		}
		if env.hasValue {
			return fmt.Errorf("secret key %q must not have a hardcoded value", secret)
		}
		if env.sync != "false" {
			return fmt.Errorf("secret key %q must set sync: false", secret)
		}
	}

	return nil
}

func TestRenderBlueprintSpecification(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "render.yaml")
	content, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("failed to read render.yaml at %q: %v", manifestPath, err)
	}
	if err := parseAndValidateRenderBlueprint(string(content)); err != nil {
		t.Fatalf("render.yaml validation failed: %v", err)
	}
}

func TestRenderBlueprintRejectsMissingSyncFalse(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "render.yaml")
	content, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("failed to read render.yaml at %q: %v", manifestPath, err)
	}
	normalized := strings.ReplaceAll(string(content), "\r\n", "\n")
	broken := strings.Replace(normalized, "      - key: SMTP_PASSWORD\n        sync: false", "      - key: SMTP_PASSWORD\n        sync: true", 1)
	if broken == normalized {
		t.Fatal("failed to construct test fixture missing sync: false")
	}
	if err := parseAndValidateRenderBlueprint(broken); err == nil {
		t.Fatal("expected validation failure when secret is missing sync: false")
	}
}

func TestProductionEnvironmentRequirements(t *testing.T) {
	t.Run("production rejects HTTP public base url", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PUBLIC_BASE_URL", "http://localhost:8080")
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_FROM", "no-reply@example.com")
		_, err := config.LoadIdentity("production")
		if err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL must be an HTTPS origin") {
			t.Fatalf("expected HTTPS error, got: %v", err)
		}
	})

	t.Run("production requires SMTP_HOST", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PUBLIC_BASE_URL", "https://halisi.onrender.com")
		t.Setenv("SMTP_HOST", "")
		_, err := config.LoadIdentity("production")
		if err == nil || !strings.Contains(err.Error(), "SMTP_HOST is required in production") {
			t.Fatalf("expected SMTP_HOST required error, got: %v", err)
		}
	})

	t.Run("production rejects SMTP_TLS_MODE none", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PUBLIC_BASE_URL", "https://halisi.onrender.com")
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_FROM", "no-reply@example.com")
		t.Setenv("SMTP_USERNAME", "smtp_user")
		t.Setenv("SMTP_PASSWORD", "smtp_pass")
		t.Setenv("SMTP_TLS_MODE", "none")
		_, err := config.LoadIdentity("production")
		if err == nil || !strings.Contains(err.Error(), "SMTP_TLS_MODE=none is permitted only for local development") {
			t.Fatalf("expected SMTP_TLS_MODE rejection, got: %v", err)
		}
	})

	t.Run("valid production identity succeeds", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PUBLIC_BASE_URL", "https://halisi.onrender.com")
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_PORT", "587")
		t.Setenv("SMTP_TLS_MODE", "starttls")
		t.Setenv("SMTP_FROM", "no-reply@example.com")
		t.Setenv("SMTP_USERNAME", "smtp_user")
		t.Setenv("SMTP_PASSWORD", "smtp_pass")
		ident, err := config.LoadIdentity("production")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ident.PublicBaseURL != "https://halisi.onrender.com" {
			t.Errorf("got PublicBaseURL %q, want https://halisi.onrender.com", ident.PublicBaseURL)
		}
		if ident.SMTPHost != "smtp.example.com" {
			t.Errorf("got SMTPHost %q, want smtp.example.com", ident.SMTPHost)
		}
	})
}
