package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	sqlmigrations "github.com/LiteyukiStudio/devops/migrations"
	"github.com/golang-migrate/migrate/v4"
	migratepostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

const (
	baselineMigrationVersion = 103
	latestMigrationVersion   = 145
)

func TestEmbeddedMigrationsContainExpectedFiles(t *testing.T) {
	entries, err := sqlmigrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}
	migrationFiles := map[string]bool{
		"000103_baseline.up.sql":                                     false,
		"000103_baseline.down.sql":                                   false,
		"000104_bridge_retained_volumes.up.sql":                      false,
		"000104_bridge_retained_volumes.down.sql":                    false,
		"000105_ai_run_checkpoints.up.sql":                           false,
		"000105_ai_run_checkpoints.down.sql":                         false,
		"000106_runtime_env_secret_uniqueness.up.sql":                false,
		"000106_runtime_env_secret_uniqueness.down.sql":              false,
		"000107_ai_tool_verification.up.sql":                         false,
		"000107_ai_tool_verification.down.sql":                       false,
		"000108_delivery_idempotency.up.sql":                         false,
		"000108_delivery_idempotency.down.sql":                       false,
		"000109_app_template_installation_components.up.sql":         false,
		"000109_app_template_installation_components.down.sql":       false,
		"000110_theme_simplification.up.sql":                         false,
		"000110_theme_simplification.down.sql":                       false,
		"000118_drop_deployment_target_concurrency_policy.up.sql":    false,
		"000118_drop_deployment_target_concurrency_policy.down.sql":  false,
		"000113_runtime_observation_render_policy.up.sql":            false,
		"000113_runtime_observation_render_policy.down.sql":          false,
		"000111_delivery_failure_codes.up.sql":                       false,
		"000111_delivery_failure_codes.down.sql":                     false,
		"000115_app_template_installation_derived_status.up.sql":     false,
		"000115_app_template_installation_derived_status.down.sql":   false,
		"000116_application_delete_code.up.sql":                      false,
		"000116_application_delete_code.down.sql":                    false,
		"000119_deployment_target_delete_code.up.sql":                false,
		"000119_deployment_target_delete_code.down.sql":              false,
		"000120_remove_remember_login.up.sql":                        false,
		"000120_remove_remember_login.down.sql":                      false,
		"000121_deployment_target_build_concurrency_policy.up.sql":   false,
		"000121_deployment_target_build_concurrency_policy.down.sql": false,
		"000122_build_job_step_progress.up.sql":                      false,
		"000122_build_job_step_progress.down.sql":                    false,
		"000123_build_run_source_commit_message.up.sql":              false,
		"000123_build_run_source_commit_message.down.sql":            false,
		"000124_build_job_current_step.up.sql":                       false,
		"000124_build_job_current_step.down.sql":                     false,
		"000125_image_repository_claim_index.up.sql":                 false,
		"000125_image_repository_claim_index.down.sql":               false,
		"000126_runtime_cluster_network_policy.up.sql":               false,
		"000126_runtime_cluster_network_policy.down.sql":             false,
		"000127_runtime_cluster_build_egress_probe.up.sql":           false,
		"000127_runtime_cluster_build_egress_probe.down.sql":         false,
		"000128_project_network_modes.up.sql":                        false,
		"000128_project_network_modes.down.sql":                      false,
		"000129_network_egress_exceptions.up.sql":                    false,
		"000129_network_egress_exceptions.down.sql":                  false,
		"000130_network_service_shares.up.sql":                       false,
		"000130_network_service_shares.down.sql":                     false,
		"000131_notification_scopes_and_runtime_alerts.up.sql":       false,
		"000131_notification_scopes_and_runtime_alerts.down.sql":     false,
		"000132_platform_app_templates.up.sql":                       false,
		"000132_platform_app_templates.down.sql":                     false,
		"000133_decouple_ai_model_usages.up.sql":                     false,
		"000133_decouple_ai_model_usages.down.sql":                   false,
		"000134_ai_run_waiting_external.up.sql":                      false,
		"000134_ai_run_waiting_external.down.sql":                    false,
		"000135_ai_run_lease.up.sql":                                 false,
		"000135_ai_run_lease.down.sql":                               false,
		"000136_ai_tool_approval_memory.up.sql":                      false,
		"000136_ai_tool_approval_memory.down.sql":                    false,
		"000137_ai_tool_preview_lock.up.sql":                         false,
		"000137_ai_tool_preview_lock.down.sql":                       false,
		"000138_drop_oauth_device_and_luna_cli.up.sql":               false,
		"000138_drop_oauth_device_and_luna_cli.down.sql":             false,
		"000139_ai_conversation_approval_mode.up.sql":                false,
		"000139_ai_conversation_approval_mode.down.sql":              false,
		"000140_reconcile_legacy_baseline_schema.up.sql":             false,
		"000140_reconcile_legacy_baseline_schema.down.sql":           false,
		"000141_add_delivery_ai_diagnoses.up.sql":                    false,
		"000141_add_delivery_ai_diagnoses.down.sql":                  false,
		"000142_add_runtime_ai_self_healing.up.sql":                  false,
		"000142_add_runtime_ai_self_healing.down.sql":                false,
		"000143_add_oauth_dynamic_client_registration.up.sql":        false,
		"000143_add_oauth_dynamic_client_registration.down.sql":      false,
		"000144_cleanup_expired_ai_run_events.up.sql":                false,
		"000144_cleanup_expired_ai_run_events.down.sql":              false,
		"000145_add_runtime_cpu_cursors.up.sql":                      false,
		"000145_add_runtime_cpu_cursors.down.sql":                    false,
	}
	migrationCount := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!strings.HasSuffix(name, ".up.sql") && !strings.HasSuffix(name, ".down.sql")) {
			continue
		}
		migrationCount++
		if _, ok := migrationFiles[name]; !ok {
			t.Fatalf("unexpected embedded migration %s", name)
		}
		migrationFiles[name] = true
	}
	if migrationCount != len(migrationFiles) {
		t.Fatalf("embedded migration file count = %d, want %d", migrationCount, len(migrationFiles))
	}
	for name, found := range migrationFiles {
		if !found {
			t.Fatalf("embedded migrations are missing %s", name)
		}
	}
}

func TestMigrateBootstrapsFreshPostgresSchema(t *testing.T) {
	databaseURL := os.Getenv("AUTH_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not configured")
	}

	adminDB, err := gorm.Open(gormpostgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	adminSQLDB, err := adminDB.DB()
	if err != nil {
		t.Fatalf("open integration database connection: %v", err)
	}
	t.Cleanup(func() { _ = adminSQLDB.Close() })

	type sourceDatabaseState struct {
		HasMigrationTable bool
		HasAISchema       bool
	}
	readSourceState := func() sourceDatabaseState {
		var state sourceDatabaseState
		if stateErr := adminDB.Raw(`SELECT
  to_regclass('schema_migrations') IS NOT NULL AS has_migration_table,
  to_regnamespace('ai') IS NOT NULL AS has_ai_schema`).Scan(&state).Error; stateErr != nil {
			t.Fatalf("inspect source integration database: %v", stateErr)
		}
		return state
	}
	sourceState := readSourceState()
	t.Cleanup(func() {
		if currentState := readSourceState(); currentState != sourceState {
			t.Errorf("migration test changed source database state: before=%+v after=%+v", sourceState, currentState)
		}
	})

	parsedURL, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse integration database URL: %v", err)
	}
	databaseName := fmt.Sprintf("luna_migration_test_%d", time.Now().UnixNano())
	if !strings.HasPrefix(databaseName, "luna_migration_test_") {
		t.Fatalf("refuse unsafe migration test database name %q", databaseName)
	}
	if err := adminDB.Exec(`CREATE DATABASE "` + databaseName + `"`).Error; err != nil {
		t.Fatalf("create isolated migration test database: %v", err)
	}
	t.Cleanup(func() {
		if dropErr := adminDB.Exec(`DROP DATABASE IF EXISTS "` + databaseName + `" WITH (FORCE)`).Error; dropErr != nil {
			t.Errorf("drop isolated migration test database: %v", dropErr)
		}
	})

	parsedURL.Path = "/" + databaseName
	parsedURL.RawPath = ""
	query := parsedURL.Query()
	query.Del("search_path")
	parsedURL.RawQuery = query.Encode()
	testDB, err := gorm.Open(gormpostgres.Open(parsedURL.String()), &gorm.Config{})
	if err != nil {
		t.Fatalf("open isolated migration test database: %v", err)
	}
	defer func() {
		if sqlDB, dbErr := testDB.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	}()

	runner := openTestMigrationRunner(t, testDB)
	if err := runner.Migrate(baselineMigrationVersion); err != nil {
		t.Fatalf("migrate database to baseline: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, baselineMigrationVersion)
	if err := testDB.Exec(`CREATE TABLE public.migration_down_sentinel (id text PRIMARY KEY)`).Error; err != nil {
		t.Fatalf("create rollback sentinel table: %v", err)
	}
	if err := testDB.Exec(`CREATE VIEW public.migration_down_external_view AS SELECT id FROM public.users`).Error; err != nil {
		t.Fatalf("create external view that depends on baseline: %v", err)
	}
	if err := runner.Steps(-1); err == nil {
		t.Fatal("baseline rollback unexpectedly deleted an external dependent view")
	}
	var dependentViewPreserved bool
	if err := testDB.Raw(`SELECT to_regclass('public.migration_down_external_view') IS NOT NULL`).Scan(&dependentViewPreserved).Error; err != nil {
		t.Fatalf("inspect external dependent view after rejected rollback: %v", err)
	}
	if !dependentViewPreserved || !testDB.Migrator().HasTable("users") {
		t.Fatal("rejected baseline rollback did not preserve external and baseline objects atomically")
	}
	var rejectedRollbackState struct {
		Version int
		Dirty   bool
	}
	if err := testDB.Raw(`SELECT version, dirty FROM schema_migrations`).Scan(&rejectedRollbackState).Error; err != nil {
		t.Fatalf("read rejected rollback migration state: %v", err)
	}
	if rejectedRollbackState.Version != -1 || !rejectedRollbackState.Dirty {
		t.Fatalf("rejected rollback migration state = %+v, want version -1 dirty", rejectedRollbackState)
	}
	if err := testDB.Exec(`DROP VIEW public.migration_down_external_view`).Error; err != nil {
		t.Fatalf("remove external dependent view: %v", err)
	}
	if err := runner.Force(baselineMigrationVersion); err != nil {
		t.Fatalf("restore clean baseline version after expected rollback rejection: %v", err)
	}
	if err := runner.Steps(-1); err != nil {
		t.Fatalf("roll back baseline: %v", err)
	}
	var remainingPublicTables int64
	if err := testDB.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename NOT IN ('schema_migrations', 'migration_down_sentinel')`).Scan(&remainingPublicTables).Error; err != nil {
		t.Fatalf("inspect public tables after baseline rollback: %v", err)
	}
	if remainingPublicTables != 0 {
		t.Fatalf("baseline rollback retained %d owned public tables", remainingPublicTables)
	}
	if !testDB.Migrator().HasTable("migration_down_sentinel") {
		t.Fatal("baseline rollback removed an unrelated external table")
	}
	var hasAISchema bool
	if err := testDB.Raw(`SELECT to_regnamespace('ai') IS NOT NULL`).Scan(&hasAISchema).Error; err != nil {
		t.Fatalf("inspect AI schema after baseline rollback: %v", err)
	}
	if hasAISchema {
		t.Fatal("baseline rollback retained the owned AI schema")
	}
	var remainingFunctions int64
	if err := testDB.Raw(`SELECT count(*)
FROM pg_proc AS procedure
JOIN pg_namespace AS namespace ON namespace.oid = procedure.pronamespace
WHERE namespace.nspname = current_schema()
  AND procedure.proname LIKE 'luna_%'`).Scan(&remainingFunctions).Error; err != nil {
		t.Fatalf("inspect functions after baseline rollback: %v", err)
	}
	if remainingFunctions != 0 {
		t.Fatalf("baseline rollback retained %d Luna functions", remainingFunctions)
	}
	if err := runner.Migrate(baselineMigrationVersion); err != nil {
		t.Fatalf("reapply baseline: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, baselineMigrationVersion)
	if err := MigrateContext(context.Background(), testDB); err != nil {
		t.Fatalf("apply migrations after baseline bootstrap: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
	if err := runner.Steps(-2); err != nil {
		t.Fatalf("roll back Phase 4 migrations: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, previousMigrationVersion(t, previousMigrationVersion(t, latestMigrationVersion)))
	if err := runner.Steps(2); err != nil {
		t.Fatalf("reapply Phase 4 migrations: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)

	assertFreshMigrationState(t, testDB)
	assertStableModelMigrationCoverage(t, testDB)
	assertActiveDeploymentStageUniqueness(t, testDB)
	assertRuntimeEnvConflictMigrationRoundTrip(t, testDB, runner)
	assertThemeSimplificationMigration(t, testDB, runner)
	assertConcurrencyPolicyRemovalMigration(t, testDB, runner)
	assertRuntimeObservationRenderPolicyMigration(t, testDB, runner)
	assertDeliveryFailureCodesMigration(t, testDB, runner)
	assertRememberLoginRemovalMigration(t, testDB, runner)
	assertBuildConcurrencyPolicyMigration(t, testDB, runner)
	assertBuildJobStepProgressMigration(t, testDB, runner)
	assertSingleColumnMigration(t, testDB, runner, 123, "build_runs", "source_commit_message")
	assertSingleColumnMigration(t, testDB, runner, 124, "build_jobs", "current_step")
	assertSingleIndexMigration(t, testDB, runner, 125, "build_runs", "idx_build_runs_target_registry_repository")
	assertSingleColumnMigration(t, testDB, runner, 126, "runtime_clusters", "network_blocked_cidrs")
	assertSingleColumnMigration(t, testDB, runner, 126, "runtime_clusters", "network_gateway_namespace")
	assertSingleColumnMigration(t, testDB, runner, 127, "runtime_clusters", "build_egress_mode")
	assertSingleColumnMigration(t, testDB, runner, 127, "runtime_clusters", "network_policy_enforcement")
	assertSingleColumnMigration(t, testDB, runner, 128, "projects", "network_ingress_mode")
	assertSingleColumnMigration(t, testDB, runner, 128, "deployment_targets", "internal_only")
	assertSingleColumnMigration(t, testDB, runner, 129, "network_egress_exception_grants", "include_builds")
	assertSingleColumnMigration(t, testDB, runner, 130, "network_service_shares", "approved_runtime_cluster_id")
	assertSingleColumnMigration(t, testDB, runner, 131, "notification_channels", "scope")
	assertSingleColumnMigration(t, testDB, runner, 131, "notification_rules", "channel_targets_json")
	assertSingleColumnMigration(t, testDB, runner, 131, "runtime_alert_incidents", "incident_kind")
	assertSingleColumnMigration(t, testDB, runner, 132, "platform_app_templates", "spec_json")
	assertOAuthDeviceAndLunaCLIRemovalMigration(t, testDB, runner)
	assertSingleColumnMigration(t, testDB, runner, 139, "ai.conversations", "approval_mode")
	assertLegacyBaselineReconciliationMigration(t, testDB, runner)
	assertOAuthDynamicClientRegistrationMigration(t, testDB, runner)
	assertAIRunEventsCleanupMigration(t, testDB, runner)
	assertRuntimeCPUCursorsMigration(t, testDB, runner)
	assertDirtyMigrationFailsClosed(t, testDB)
}

func assertRuntimeCPUCursorsMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	if err := runner.Migrate(144); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("roll back to 144 before runtime_cpu_cursors migration test: %v", err)
	}
	if db.Migrator().HasTable("runtime_cpu_cursors") {
		t.Fatal("expected 000145.down.sql to drop public.runtime_cpu_cursors")
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("reapply migration 144 -> 145: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
	if !db.Migrator().HasTable("runtime_cpu_cursors") {
		t.Fatal("expected 000145.up.sql to create public.runtime_cpu_cursors")
	}
	var reloptions string
	if err := db.Raw(`SELECT COALESCE(array_to_string(reloptions, ','), '') FROM pg_class WHERE oid = 'public.runtime_cpu_cursors'::regclass`).Scan(&reloptions).Error; err != nil {
		t.Fatalf("inspect reloptions for public.runtime_cpu_cursors: %v", err)
	}
	for _, wantOpt := range []string{"autovacuum_vacuum_scale_factor=0.05", "autovacuum_analyze_scale_factor=0.02"} {
		if !strings.Contains(reloptions, wantOpt) {
			t.Fatalf("reloptions for public.runtime_cpu_cursors = %q, missing %q", reloptions, wantOpt)
		}
	}
	if err := db.Exec(`INSERT INTO public.runtime_clusters (id, name) VALUES ('rcl_cursor_chk', 'Cursor Check') ON CONFLICT (id) DO NOTHING`).Error; err != nil {
		t.Fatalf("seed cluster for runtime_cpu_cursors check test: %v", err)
	}
	if err := db.Exec(`INSERT INTO public.projects (id, identifier, kubernetes_namespace, name, created_at, updated_at) VALUES ('prj_cursor_chk', 'cursor-chk', 'luna-cursor-chk', 'Cursor Chk', now(), now()) ON CONFLICT (id) DO NOTHING`).Error; err != nil {
		t.Fatalf("seed project for runtime_cpu_cursors check test: %v", err)
	}
	if err := db.Exec(`INSERT INTO public.applications (id, project_id, identifier, name, created_at, updated_at) VALUES ('app_cursor_chk', 'prj_cursor_chk', 'api', 'API', now(), now()) ON CONFLICT (id) DO NOTHING`).Error; err != nil {
		t.Fatalf("seed application for runtime_cpu_cursors check test: %v", err)
	}
	if err := db.Exec(`INSERT INTO public.deployment_targets (id, project_id, application_id, name, stage, created_at, updated_at) VALUES ('dplt_cursor_chk', 'prj_cursor_chk', 'app_cursor_chk', 'prod', 'prod', now(), now()) ON CONFLICT (id) DO NOTHING`).Error; err != nil {
		t.Fatalf("seed deployment target for runtime_cpu_cursors check test: %v", err)
	}
	if err := db.Exec(`INSERT INTO public.runtime_cpu_cursors (runtime_cluster_id, deployment_target_id, pod_uid, container_name, period_start, usage_core_nano_seconds, sample_at) VALUES ('rcl_cursor_chk', 'dplt_cursor_chk', 'uid_chk', 'app', now(), -1, now())`).Error; err == nil {
		t.Fatal("expected negative usage_core_nano_seconds to violate CHECK constraint")
	}
	if err := db.Exec(`INSERT INTO public.runtime_cpu_cursors (runtime_cluster_id, deployment_target_id, pod_uid, container_name, period_start, usage_core_nano_seconds, sample_at) VALUES ('rcl_cursor_chk', 'dplt_cursor_chk', '', 'app', now(), 1, now())`).Error; err == nil {
		t.Fatal("expected empty pod_uid to violate runtime_cpu_cursors_identity_nonempty CHECK constraint")
	}
	if err := db.Exec(`INSERT INTO public.runtime_cpu_cursors (runtime_cluster_id, deployment_target_id, pod_uid, container_name, period_start, usage_core_nano_seconds, sample_at) VALUES ('rcl_cursor_chk', 'dplt_cursor_chk', 'uid_chk_ok', 'app', now(), 42, now())`).Error; err != nil {
		t.Fatalf("insert valid runtime_cpu_cursors row: %v", err)
	}
	for _, cleanupStmt := range []string{
		`DELETE FROM public.deployment_targets WHERE id = 'dplt_cursor_chk'`,
		`DELETE FROM public.applications WHERE id = 'app_cursor_chk'`,
		`DELETE FROM public.projects WHERE id = 'prj_cursor_chk'`,
		`DELETE FROM public.runtime_clusters WHERE id = 'rcl_cursor_chk'`,
	} {
		if err := db.Exec(cleanupStmt).Error; err != nil {
			t.Fatalf("cleanup runtime_cpu_cursors check fixtures (%s): %v", cleanupStmt, err)
		}
	}
	var cascadedCount int64
	if err := db.Raw(`SELECT count(*) FROM public.runtime_cpu_cursors WHERE pod_uid = 'uid_chk_ok'`).Scan(&cascadedCount).Error; err != nil {
		t.Fatalf("verify ON DELETE CASCADE on runtime_cpu_cursors: %v", err)
	}
	if cascadedCount != 0 {
		t.Fatalf("expected ON DELETE CASCADE to remove runtime_cpu_cursors row, got count=%d", cascadedCount)
	}
}

func assertAIRunEventsCleanupMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	if err := runner.Migrate(143); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("roll back to 143 before AI run_events cleanup migration test: %v", err)
	}
	var retentionIndexDef string
	if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = 'ai' AND indexname = 'idx_ai_runs_retention_terminal'`).Scan(&retentionIndexDef).Error; err != nil {
		t.Fatalf("inspect ai.idx_ai_runs_retention_terminal at version 143: %v", err)
	}
	if retentionIndexDef != "" {
		t.Fatalf("expected 000144.down.sql to drop ai.idx_ai_runs_retention_terminal, got %q", retentionIndexDef)
	}
	for _, relName := range []string{"ai.run_events", "public.runtime_observations"} {
		var reloptions *string
		if err := db.Raw(`SELECT array_to_string(reloptions, ',') FROM pg_class WHERE oid = ?::regclass`, relName).Scan(&reloptions).Error; err != nil {
			t.Fatalf("inspect reloptions for %s at version 143: %v", relName, err)
		}
		if reloptions != nil && *reloptions != "" {
			t.Fatalf("expected 000144.down.sql to reset reloptions on %s, got %q", relName, *reloptions)
		}
	}

	seedStatements := []string{
		`INSERT INTO public.users (id, email, name, role) VALUES ('usr_mig_144', 'mig144@example.com', 'Mig 144', 'user') ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO ai.conversations (id, owner_user_id, title) VALUES ('conv_mig_144', 'usr_mig_144', 'Migration 144 Conversation')`,
		`INSERT INTO ai.turns (id, conversation_id, turn_index, status, input, selected_run_id, created_at) VALUES
			('turn_mig_144_old', 'conv_mig_144', 0, 'completed', 'old prompt', 'run_mig_144_completed_old', now() - interval '20 days'),
			('turn_mig_144_active', 'conv_mig_144', 1, 'running', 'active prompt', 'run_mig_144_running_old', now() - interval '20 days'),
			('turn_mig_144_recent', 'conv_mig_144', 2, 'completed', 'recent prompt', 'run_mig_144_completed_recent', now() - interval '3 days')`,
		`INSERT INTO ai.runs (
			id, owner_user_id, conversation_id, turn_id, run_index, status, prompt_version, tool_catalog_digest, actor_session_id, created_at, completed_at
		) VALUES
			('run_mig_144_completed_old', 'usr_mig_144', 'conv_mig_144', 'turn_mig_144_old', 0, 'completed', 'v1', 'dig', 'ses_mig_144', now() - interval '20 days', now() - interval '20 days'),
			('run_mig_144_interrupted_old', 'usr_mig_144', 'conv_mig_144', 'turn_mig_144_old', 1, 'interrupted', 'v1', 'dig', 'ses_mig_144', now() - interval '20 days', NULL),
			('run_mig_144_running_old', 'usr_mig_144', 'conv_mig_144', 'turn_mig_144_active', 0, 'running', 'v1', 'dig', 'ses_mig_144', now() - interval '20 days', NULL),
			('run_mig_144_waiting_old', 'usr_mig_144', 'conv_mig_144', 'turn_mig_144_active', 1, 'waiting_approval', 'v1', 'dig', 'ses_mig_144', now() - interval '20 days', NULL),
			('run_mig_144_resumed_recent', 'usr_mig_144', 'conv_mig_144', 'turn_mig_144_recent', 1, 'completed', 'v1', 'dig', 'ses_mig_144', now() - interval '20 days', now() - interval '3 days'),
			('run_mig_144_completed_recent', 'usr_mig_144', 'conv_mig_144', 'turn_mig_144_recent', 0, 'completed', 'v1', 'dig', 'ses_mig_144', now() - interval '3 days', now() - interval '3 days')`,
		`INSERT INTO ai.run_events (id, run_id, event_sequence, type, data, created_at) VALUES
			('evt_mig_144_completed_old', 'run_mig_144_completed_old', 1, 'item.delta', '{}'::jsonb, now() - interval '20 days'),
			('evt_mig_144_interrupted_old', 'run_mig_144_interrupted_old', 1, 'run.interrupted', '{}'::jsonb, now() - interval '20 days'),
			('evt_mig_144_running_old', 'run_mig_144_running_old', 1, 'run.started', '{}'::jsonb, now() - interval '20 days'),
			('evt_mig_144_waiting_old', 'run_mig_144_waiting_old', 1, 'approval.requested', '{}'::jsonb, now() - interval '20 days'),
			('evt_mig_144_resumed_early', 'run_mig_144_resumed_recent', 1, 'run.started', '{}'::jsonb, now() - interval '20 days'),
			('evt_mig_144_completed_recent', 'run_mig_144_completed_recent', 1, 'run.completed', '{}'::jsonb, now() - interval '3 days')`,
		`INSERT INTO ai.items (id, run_id, turn_id, timeline_index, type, status, content, created_at) VALUES
			('item_mig_144_old', 'run_mig_144_completed_old', 'turn_mig_144_old', 0, 'assistant_message', 'completed', '{"text":"preserved answer"}'::jsonb, now() - interval '20 days')`,
		`INSERT INTO ai.conversation_summaries (conversation_id, covered_through_turn_index, compression_version, source_turn_count, content, created_at) VALUES
			('conv_mig_144', 0, 1, 1, '{"summary":"preserved"}'::jsonb, now() - interval '20 days')`,
	}
	for _, stmt := range seedStatements {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("seed AI history at version 143: %v\nSQL: %s", err, stmt)
		}
	}

	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("upgrade migration 143 -> 144: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)

	if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = 'ai' AND indexname = 'idx_ai_runs_retention_terminal'`).Scan(&retentionIndexDef).Error; err != nil {
		t.Fatalf("inspect ai.idx_ai_runs_retention_terminal after upgrade: %v", err)
	}
	if !strings.Contains(retentionIndexDef, "COALESCE(completed_at, created_at)") || !strings.Contains(retentionIndexDef, "WHERE (status = ANY") {
		t.Fatalf("unexpected ai.idx_ai_runs_retention_terminal definition: %q", retentionIndexDef)
	}
	for _, relName := range []string{"ai.run_events", "public.runtime_observations"} {
		var reloptions string
		if err := db.Raw(`SELECT COALESCE(array_to_string(reloptions, ','), '') FROM pg_class WHERE oid = ?::regclass`, relName).Scan(&reloptions).Error; err != nil {
			t.Fatalf("inspect reloptions for %s after upgrade: %v", relName, err)
		}
		for _, wantOpt := range []string{"autovacuum_vacuum_scale_factor=0.05", "autovacuum_analyze_scale_factor=0.02"} {
			if !strings.Contains(reloptions, wantOpt) {
				t.Fatalf("reloptions for %s = %q, missing %q", relName, reloptions, wantOpt)
			}
		}
	}

	var remainingEventIDs []string
	if err := db.Raw(`SELECT id FROM ai.run_events WHERE id LIKE 'evt_mig_144_%' ORDER BY id`).Scan(&remainingEventIDs).Error; err != nil {
		t.Fatalf("query remaining ai.run_events after migration 144: %v", err)
	}
	wantEvents := []string{"evt_mig_144_completed_recent", "evt_mig_144_resumed_early", "evt_mig_144_running_old", "evt_mig_144_waiting_old"}
	if strings.Join(remainingEventIDs, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("remaining ai.run_events = %v, want %v", remainingEventIDs, wantEvents)
	}

	var preservedCounts struct {
		Runs      int64
		Items     int64
		Summaries int64
	}
	if err := db.Raw(`SELECT
		(SELECT count(*) FROM ai.runs WHERE conversation_id = 'conv_mig_144') AS runs,
		(SELECT count(*) FROM ai.items WHERE id = 'item_mig_144_old') AS items,
		(SELECT count(*) FROM ai.conversation_summaries WHERE conversation_id = 'conv_mig_144') AS summaries`).Scan(&preservedCounts).Error; err != nil {
		t.Fatalf("inspect preserved AI conversation records: %v", err)
	}
	if preservedCounts.Runs != 6 || preservedCounts.Items != 1 || preservedCounts.Summaries != 1 {
		t.Fatalf("preserved AI conversation records = %+v, want runs=6 items=1 summaries=1", preservedCounts)
	}

	cleanupStatements := []string{
		`DELETE FROM ai.conversation_summaries WHERE conversation_id = 'conv_mig_144'`,
		`DELETE FROM ai.items WHERE id = 'item_mig_144_old'`,
		`DELETE FROM ai.run_events WHERE id LIKE 'evt_mig_144_%'`,
		`DELETE FROM ai.runs WHERE conversation_id = 'conv_mig_144'`,
		`DELETE FROM ai.turns WHERE conversation_id = 'conv_mig_144'`,
		`DELETE FROM ai.conversations WHERE id = 'conv_mig_144'`,
		`DELETE FROM public.users WHERE id = 'usr_mig_144'`,
	}
	for _, stmt := range cleanupStatements {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("clean mig 144 test rows: %v", err)
		}
	}
}

func assertOAuthDynamicClientRegistrationMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	if err := runner.Migrate(latestMigrationVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate to latest before OAuth DCR test: %v", err)
	}
	if err := db.Exec(`
		INSERT INTO public.users (id, email, name, role) VALUES ('usr_mig_143', 'mig143@example.com', 'Mig 143', 'user')
		ON CONFLICT (id) DO NOTHING;
		INSERT INTO public.oauth_applications (
			id, owner_user_id, name, client_id, client_secret_hash, token_endpoint_auth_method, registration_source, redirect_uris, allowed_scopes
		) VALUES (
			'oapp_mig_143_dyn', NULL, 'Dyn Client', 'cli_mig_143_dyn', '', 'none', 'dynamic', '["http://127.0.0.1:8080/cb"]', 'project:read'
		);
		INSERT INTO public.access_tokens (
			id, user_id, name, scope, token_hash, source, oauth_application_id, oauth_grant_id, oauth_family_id
		) VALUES (
			'tok_mig_143_dyn', 'usr_mig_143', 'Dyn Client', 'project:read', 'hash_mig_143_dyn', 'oauth', 'oapp_mig_143_dyn', 'ogrt_mig_143', 'ofam_mig_143'
		);
	`).Error; err != nil {
		t.Fatalf("seed dynamic OAuth app & token at version 143: %v", err)
	}
	// Bidirectional secret constraint must reject 'none' with a non-empty secret hash.
	if err := db.Exec(`
		INSERT INTO public.oauth_applications (
			id, name, client_id, client_secret_hash, token_endpoint_auth_method, registration_source, redirect_uris, allowed_scopes
		) VALUES (
			'oapp_mig_143_bad', 'Bad', 'cli_mig_143_bad', 'non_empty_hash', 'none', 'dynamic', '["http://127.0.0.1:8080/cb"]', 'project:read'
		)
	`).Error; err == nil {
		t.Fatal("expected chk_oauth_applications_public_secret_consistency to reject none client with non-empty hash")
	}

	if err := runner.Migrate(142); err != nil {
		t.Fatalf("roll back migration 143 -> 142: %v", err)
	}
	var orphanTokens int64
	if err := db.Table("access_tokens").Where("id = ?", "tok_mig_143_dyn").Count(&orphanTokens).Error; err != nil {
		t.Fatalf("count orphan access_tokens after 143 rollback: %v", err)
	}
	if orphanTokens != 0 {
		t.Fatalf("expected 000143.down.sql to delete dynamic OAuth access_tokens, got %d", orphanTokens)
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("reapply migration 143: %v", err)
	}
	if err := db.Exec(`DELETE FROM public.users WHERE id = 'usr_mig_143'`).Error; err != nil {
		t.Fatalf("clean mig 143 user: %v", err)
	}
}

func assertLegacyBaselineReconciliationMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	if err := runner.Migrate(139); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("roll back to 139 before legacy reconciliation test: %v", err)
	}
	legacySetup := []string{
		`ALTER TABLE public.auth_admission_policies RENAME COLUMN allow_oidc_login TO allow_o_id_c_login`,
		`ALTER TABLE public.auth_admission_policies RENAME COLUMN allowed_oidc_groups TO allowed_o_id_c_groups`,
		`ALTER TABLE public.auth_admission_policies ALTER COLUMN allowed_o_id_c_groups DROP NOT NULL, ALTER COLUMN allowed_o_id_c_groups DROP DEFAULT`,
		`ALTER TABLE public.auth_admission_policies RENAME COLUMN require_verified_oidc_email TO require_verified_o_id_c_email`,
		`INSERT INTO public.auth_admission_policies (id, allow_local_login, allow_o_id_c_login, allowed_o_id_c_groups, require_verified_o_id_c_email, default_role) VALUES ('auth_admission_policy_default', false, true, 'beta-group', false, 'user') ON CONFLICT (id) DO UPDATE SET allow_local_login = false, allow_o_id_c_login = true, allowed_o_id_c_groups = 'beta-group', require_verified_o_id_c_email = false`,
		`CREATE TABLE public.step_up_assertions (id text PRIMARY KEY)`,
		`ALTER TABLE public.applications ADD COLUMN data_retention_mode text NOT NULL DEFAULT 'retain'`,
		`ALTER TABLE ai.runs ADD COLUMN lease_owner text`,
		`ALTER TABLE ai.runs ALTER COLUMN actor_session_id DROP NOT NULL`,
		`ALTER TABLE public.project_members DROP CONSTRAINT IF EXISTS project_members_project_id_user_id_key`,
	}
	for _, stmt := range legacySetup {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("seed legacy drift %q: %v", stmt, err)
		}
	}

	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("apply legacy baseline reconciliation migration: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
	assertSlimmingMigrationRemovals(t, db)
	assertStableModelMigrationCoverage(t, db)

	var policy model.AuthAdmissionPolicy
	if err := db.First(&policy, "id = ?", "auth_admission_policy_default").Error; err != nil {
		t.Fatalf("read reconciled admission policy: %v", err)
	}
	if policy.AllowLocalLogin || !policy.AllowOIDCLogin || policy.AllowedOIDCGroups != "beta-group" || policy.RequireVerifiedOIDCEmail {
		t.Fatalf("unexpected reconciled admission policy: %#v", policy)
	}
	if db.Migrator().HasTable("step_up_assertions") {
		t.Fatal("reconciliation retained retired table step_up_assertions")
	}
	if err := db.Exec(`DELETE FROM public.auth_admission_policies WHERE id = 'auth_admission_policy_default'`).Error; err != nil {
		t.Fatalf("clean reconciled admission policy row: %v", err)
	}
}

func assertOAuthDeviceAndLunaCLIRemovalMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const removalVersion = 138
	if err := runner.Migrate(removalVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply OAuth device and Luna CLI removal migration: %v", err)
	}
	if db.Migrator().HasTable("oauth_device_authorizations") {
		t.Fatal("OAuth device removal retained oauth_device_authorizations")
	}
	if err := runner.Migrate(previousMigrationVersion(t, removalVersion)); err != nil {
		t.Fatalf("roll back OAuth device and Luna CLI removal migration: %v", err)
	}
	if !db.Migrator().HasTable("oauth_device_authorizations") {
		t.Fatal("OAuth device removal rollback did not restore oauth_device_authorizations")
	}
	var restoredCLIApp int64
	if err := db.Table("oauth_applications").Where("id = ?", "oapp_luna_cli").Count(&restoredCLIApp).Error; err != nil {
		t.Fatalf("count restored oapp_luna_cli: %v", err)
	}
	if restoredCLIApp != 1 {
		t.Fatalf("restored oapp_luna_cli count = %d, want 1", restoredCLIApp)
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after OAuth device round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func assertConcurrencyPolicyRemovalMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const removalVersion = 118
	if err := runner.Migrate(removalVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply concurrency policy removal migration: %v", err)
	}
	if db.Migrator().HasColumn("deployment_targets", "concurrency_policy") {
		t.Fatal("concurrency policy removal retained deployment_targets.concurrency_policy")
	}
	if err := runner.Steps(-1); err != nil {
		t.Fatalf("roll back concurrency policy removal migration: %v", err)
	}
	if !db.Migrator().HasColumn("deployment_targets", "concurrency_policy") {
		t.Fatal("concurrency policy removal rollback did not restore deployment_targets.concurrency_policy")
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after concurrency policy round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func assertRememberLoginRemovalMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const removalVersion = 120
	if err := runner.Migrate(removalVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply remember login removal migration: %v", err)
	}
	if db.Migrator().HasTable("user_remember_tokens") || db.Migrator().HasColumn("user_sessions", "remember_family_id") {
		t.Fatal("remember login removal retained user_remember_tokens or user_sessions.remember_family_id")
	}
	if err := runner.Migrate(previousMigrationVersion(t, removalVersion)); err != nil {
		t.Fatalf("roll back remember login removal migration: %v", err)
	}
	if !db.Migrator().HasTable("user_remember_tokens") || !db.Migrator().HasColumn("user_sessions", "remember_family_id") {
		t.Fatal("remember login removal rollback did not restore its schema")
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after remember login round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func assertBuildConcurrencyPolicyMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const policyVersion = 121
	if err := runner.Migrate(policyVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply build concurrency policy migration: %v", err)
	}
	if !db.Migrator().HasColumn("deployment_targets", "build_concurrency_policy") {
		t.Fatal("build concurrency policy migration did not add deployment_targets.build_concurrency_policy")
	}
	var defaultValue string
	if err := db.Raw(`SELECT column_default FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'deployment_targets' AND column_name = 'build_concurrency_policy'`).Scan(&defaultValue).Error; err != nil {
		t.Fatalf("read build concurrency policy default: %v", err)
	}
	if !strings.Contains(defaultValue, "'queue'") {
		t.Fatalf("build concurrency policy default = %q, want queue", defaultValue)
	}
	if err := runner.Migrate(previousMigrationVersion(t, policyVersion)); err != nil {
		t.Fatalf("roll back build concurrency policy migration: %v", err)
	}
	if db.Migrator().HasColumn("deployment_targets", "build_concurrency_policy") {
		t.Fatal("build concurrency policy rollback retained deployment_targets.build_concurrency_policy")
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after build concurrency policy round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func assertBuildJobStepProgressMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const progressVersion = 122
	if err := runner.Migrate(progressVersion); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply build job step progress migration: %v", err)
	}
	for _, column := range []string{"steps_completed", "steps_total"} {
		if !db.Migrator().HasColumn("build_jobs", column) {
			t.Fatalf("build job step progress migration did not add build_jobs.%s", column)
		}
	}
	if err := runner.Migrate(previousMigrationVersion(t, progressVersion)); err != nil {
		t.Fatalf("roll back build job step progress migration: %v", err)
	}
	if db.Migrator().HasColumn("build_jobs", "steps_completed") || db.Migrator().HasColumn("build_jobs", "steps_total") {
		t.Fatal("build job step progress rollback retained its columns")
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after build job step progress round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

// assertSingleColumnMigration 验证只新增一列的迁移可以应用、回滚并恢复到最新版本。
func assertSingleColumnMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate, version uint, table string, column string) {
	t.Helper()
	if err := runner.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply migration %d: %v", version, err)
	}
	if !db.Migrator().HasColumn(table, column) {
		t.Fatalf("migration %d did not add %s.%s", version, table, column)
	}
	if err := runner.Migrate(previousMigrationVersion(t, version)); err != nil {
		t.Fatalf("roll back migration %d: %v", version, err)
	}
	if db.Migrator().HasColumn(table, column) {
		t.Fatalf("migration %d rollback retained %s.%s", version, table, column)
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after migration %d round trip: %v", version, err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func assertSingleIndexMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate, version uint, table string, index string) {
	t.Helper()
	if err := runner.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply migration %d: %v", version, err)
	}
	if !db.Migrator().HasIndex(table, index) {
		t.Fatalf("migration %d did not add %s.%s", version, table, index)
	}
	if err := runner.Migrate(previousMigrationVersion(t, version)); err != nil {
		t.Fatalf("roll back migration %d: %v", version, err)
	}
	if db.Migrator().HasIndex(table, index) {
		t.Fatalf("migration %d rollback retained %s.%s", version, table, index)
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after migration %d round trip: %v", version, err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func TestMigrateRejectsUnversionedNonEmptySchema(t *testing.T) {
	databaseURL := os.Getenv("AUTH_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not configured")
	}

	adminDB, err := gorm.Open(gormpostgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	schemaName := fmt.Sprintf("unversioned_schema_test_%d", time.Now().UnixNano())
	if err := adminDB.Exec(`CREATE SCHEMA "` + schemaName + `"`).Error; err != nil {
		t.Fatalf("create integration schema: %v", err)
	}
	t.Cleanup(func() {
		_ = adminDB.Exec(`DROP SCHEMA IF EXISTS "` + schemaName + `" CASCADE`).Error
		if sqlDB, dbErr := adminDB.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	})

	parsedURL, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse integration database URL: %v", err)
	}
	query := parsedURL.Query()
	query.Set("search_path", schemaName)
	parsedURL.RawQuery = query.Encode()
	db, err := gorm.Open(gormpostgres.Open(parsedURL.String()), &gorm.Config{})
	if err != nil {
		t.Fatalf("open unversioned integration schema: %v", err)
	}
	if err := db.Exec(`CREATE TABLE legacy_data (id text PRIMARY KEY)`).Error; err != nil {
		t.Fatalf("create unversioned table: %v", err)
	}

	err = MigrateContext(context.Background(), db)
	if !errors.Is(err, errUnversionedNonEmptySchema) {
		t.Fatalf("unversioned non-empty schema error = %v, want %v", err, errUnversionedNonEmptySchema)
	}
	if db.Migrator().HasTable("schema_migrations") {
		t.Fatal("failed preflight unexpectedly created schema_migrations")
	}
}

func assertFreshMigrationState(t *testing.T, db *gorm.DB) {
	t.Helper()

	var migrationState struct {
		Version uint
		Dirty   bool
	}
	if err := db.Raw(`SELECT version, dirty FROM schema_migrations`).Scan(&migrationState).Error; err != nil {
		t.Fatalf("read migration state: %v", err)
	}
	if migrationState.Dirty {
		t.Fatalf("fresh database migration is dirty at version %d", migrationState.Version)
	}
	if migrationState.Version != latestMigrationVersion {
		t.Fatalf("migration version = %d, want %d", migrationState.Version, latestMigrationVersion)
	}
	assertSlimmingMigrationRemovals(t, db)
	assertBaselineConstraintsAndDefaults(t, db)
	assertBaselineSeedData(t, db)

	for _, table := range []string{
		"billing_rate_rules",
		"billing_usage_records",
		"billing_ledger_entries",
		"user_wallets",
		"service_bindings",
		"project_topology_edges",
		"oauth_applications",
		"oauth_grants",
		"oauth_authorization_codes",
		"oauth_refresh_tokens",
		"auth_registration_settings",
		"platform_mail_settings",
		"email_registration_challenges",
		"user_notification_preferences",
		"inbox_messages",
		"inbox_action_requests",
		"project_volume_quota_usage",
		"project_volume_quota_reservations",
		"platform_app_templates",
		"runtime_cpu_cursors",
		"ai.conversation_summaries",
		"ai.model_usages",
		"ai.run_checkpoints",
	} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("fresh database is missing table %s", table)
		}
	}
	for _, table := range []string{"ai.ui_actions", "ai.tool_approval_exemptions", "ai.model_credit_holds", "kube_access_bindings", "oauth_device_authorizations"} {
		if db.Migrator().HasTable(table) {
			t.Fatalf("fresh database still contains retired table %s", table)
		}
	}
	for _, expected := range []struct {
		table  string
		column string
	}{
		{table: "billing_usage_records", column: "billed_user_id"},
		{table: "billing_ledger_entries", column: "idempotency_key"},
		{table: "billing_ledger_entries", column: "user_id"},
		{table: "access_tokens", column: "oauth_application_id"},
		{table: "access_tokens", column: "oauth_family_id"},
		{table: "access_tokens", column: "oauth_grant_id"},
		{table: "oauth_refresh_tokens", column: "family_id"},
		{table: "runtime_clusters", column: "delete_status"},
		{table: "audit_logs", column: "metadata"},
		{table: "auth_registration_settings", column: "allow_oidc_registration"},
		{table: "platform_mail_settings", column: "personal_email_cooldown_seconds"},
		{table: "notification_channels", column: "owner_user_id"},
		{table: "notification_deliveries", column: "recipient_user_id"},
		{table: "user_sessions", column: "primary_authenticated_at"},
		{table: "projects", column: "identifier"},
		{table: "projects", column: "kubernetes_namespace"},
		{table: "projects", column: "web_console_enabled"},
		{table: "applications", column: "identifier"},
		{table: "deployment_targets", column: "kubernetes_name"},
		{table: "deployment_targets", column: "web_console_enabled"},
		{table: "inbox_messages", column: "recipient_user_id"},
		{table: "inbox_messages", column: "params_json"},
		{table: "inbox_action_requests", column: "row_version"},
		{table: "volume_transfers", column: "logical_bytes"},
		{table: "volume_transfers", column: "data_sha256"},
		{table: "volume_transfers", column: "execution_generation"},
		{table: "volume_transfers", column: "creation_lease_owner"},
		{table: "volume_transfers", column: "creation_lease_expires_at"},
		{table: "volume_transfers", column: "job_created_at"},
		{table: "ai.conversations", column: "approval_mode"},
		{table: "ai.runs", column: "next_item_position"},
		{table: "ai.runs", column: "next_event_sequence"},
		{table: "ai.runs", column: "max_context_tokens"},
		{table: "ai.runs", column: "max_output_tokens"},
		{table: "ai.runs", column: "actor_session_id"},
		{table: "ai.runs", column: "row_version"},
		{table: "ai.runs", column: "wake_at"},
		{table: "ai.runs", column: "lease_expires_at"},
		{table: "ai.tool_calls", column: "input_mode"},
		{table: "ai.tool_calls", column: "approval_decision"},
		{table: "ai.tool_calls", column: "row_version"},
		{table: "ai.tool_calls", column: "execution_count"},
		{table: "ai.tool_calls", column: "idempotency_key"},
		{table: "ai.tool_calls", column: "verification_for_tool_call_id"},
		{table: "ai.tool_calls", column: "preview_lock"},
		{table: "ai.tool_calls", column: "approval_preview"},
		{table: "ai.conversation_tool_approvals", column: "conversation_id"},
		{table: "ai.conversation_tool_approvals", column: "operation_id"},
		{table: "ai.conversation_tool_approvals", column: "granted_by_tool_call_id"},
		{table: "build_runs", column: "idempotency_key"},
		{table: "build_runs", column: "idempotency_request_hash"},
		{table: "releases", column: "idempotency_key"},
		{table: "releases", column: "idempotency_request_hash"},
		{table: "ai_models", column: "max_context_tokens"},
		{table: "ai_models", column: "max_output_tokens"},
		{table: "ai.items", column: "revision"},
	} {
		if !db.Migrator().HasColumn(expected.table, expected.column) {
			t.Fatalf("fresh database is missing %s.%s", expected.table, expected.column)
		}
	}
	if db.Migrator().HasColumn("ai.runs", "graph_version") {
		t.Fatal("fresh database contains obsolete ai.runs.graph_version")
	}
	for _, obsolete := range []struct {
		table  string
		column string
	}{
		{table: "auth_registration_settings", column: "smtp_host"},
		{table: "auth_registration_settings", column: "smtp_password_ref"},
		{table: "applications", column: "source_type"},
		{table: "applications", column: "repository_url"},
		{table: "applications", column: "image_reference"},
		{table: "applications", column: "git_account_id"},
		{table: "applications", column: "service_port"},
		{table: "applications", column: "data_retention_mode"},
		{table: "deployment_targets", column: "build_config_id"},
		{table: "deployment_targets", column: "service_port"},
		{table: "deployment_targets", column: "runtime_config_set_ids"},
		{table: "deployment_targets", column: "config_refs"},
		{table: "deployment_targets", column: "namespace"},
		{table: "runtime_clusters", column: "kube_gateway_enabled"},
		{table: "runtime_clusters", column: "kube_gateway_extra_resource_rules"},
		{table: "runtime_clusters", column: "kube_gateway_drain_until"},
		{table: "runtime_clusters", column: "kube_gateway_cleanup_completed_at"},
		{table: "runtime_observations", column: "management_source"},
		{table: "runtime_observations", column: "resource_kind"},
		{table: "runtime_observations", column: "resource_uid"},
		{table: "runtime_observations", column: "application_id"},
	} {
		if db.Migrator().HasColumn(obsolete.table, obsolete.column) {
			t.Fatalf("fresh database contains obsolete %s.%s", obsolete.table, obsolete.column)
		}
	}
	for _, column := range []string{"client_instance_id", "run_actor_grant_ciphertext", "lease_owner", "heartbeat_at"} {
		if db.Migrator().HasColumn("ai.runs", column) {
			t.Fatalf("fresh database contains obsolete ai.runs.%s", column)
		}
	}
	var leaseFunctionCount int64
	if err := db.Raw(`SELECT count(*)
		FROM pg_proc AS procedure
		JOIN pg_namespace AS namespace ON namespace.oid = procedure.pronamespace
		WHERE namespace.nspname = 'ai'
		  AND procedure.proname IN ('claim_next_run', 'renew_run_lease', 'release_run_lease')`).Scan(&leaseFunctionCount).Error; err != nil {
		t.Fatalf("inspect retired AI lease functions: %v", err)
	}
	if leaseFunctionCount != 0 {
		t.Fatalf("fresh database contains %d retired AI lease functions", leaseFunctionCount)
	}
	for _, table := range []string{
		"o_auth_applications",
		"o_auth_grants",
		"o_auth_authorization_codes",
		"o_auth_refresh_tokens",
	} {
		if db.Migrator().HasTable(table) {
			t.Fatalf("fresh database contains legacy OAuth table %s", table)
		}
	}
	for _, column := range []string{"o_auth_application_id", "o_auth_grant_id"} {
		if db.Migrator().HasColumn("access_tokens", column) {
			t.Fatalf("fresh database contains legacy access_tokens.%s", column)
		}
	}
	for _, obsolete := range []struct {
		table  string
		column string
	}{
		{table: "runtime_clusters", column: "status"},
		{table: "runtime_clusters", column: "last_checked_at"},
		{table: "service_bindings", column: "last_check_status"},
		{table: "service_bindings", column: "last_checked_at"},
		{table: "gateway_routes", column: "certificate_status"},
		{table: "gateway_routes", column: "certificate_message"},
		{table: "gateway_routes", column: "certificate_not_after"},
		{table: "gateway_routes", column: "certificate_issuer_kind"},
		{table: "gateway_routes", column: "certificate_issuer_name"},
		{table: "gateway_routes", column: "dns_status"},
		{table: "gateway_routes", column: "status"},
		{table: "git_accounts", column: "status"},
		{table: "repository_bindings", column: "webhook_status"},
		{table: "notification_channels", column: "last_delivery_status"},
		{table: "notification_channels", column: "last_delivery_error"},
		{table: "notification_channels", column: "last_delivered_at"},
		{table: "notification_rules", column: "last_matched_event_id"},
	} {
		if db.Migrator().HasColumn(obsolete.table, obsolete.column) {
			t.Fatalf("fresh database contains persisted live observation %s.%s", obsolete.table, obsolete.column)
		}
	}
	if !db.Migrator().HasColumn("repository_bindings", "webhook_enabled") {
		t.Fatal("fresh database is missing desired-state repository_bindings.webhook_enabled")
	}
	if db.Migrator().HasColumn("users", "auth_type") {
		t.Fatal("fresh database contains obsolete users.auth_type")
	}
	for _, table := range []string{"projects", "applications"} {
		if db.Migrator().HasColumn(table, "slug") {
			t.Fatalf("fresh database contains obsolete %s.slug", table)
		}
	}
	for _, expected := range []struct {
		name      string
		fragments []string
	}{
		{
			name:      "idx_deployment_targets_application_stage_active",
			fragments: []string{"UNIQUE INDEX", "WHERE (deleted_at IS NULL)"},
		},
		{
			name:      "idx_inbox_messages_dedup_key",
			fragments: []string{"UNIQUE INDEX", "WHERE (dedup_key IS NOT NULL)"},
		},
		{name: "idx_platform_events_retention"},
		{name: "idx_notification_deliveries_retention_terminal", fragments: []string{"WHERE (status = ANY"}},
		{name: "idx_build_runs_retention_terminal"},
		{name: "idx_build_runs_target_registry_repository"},
		{name: "idx_release_logs_retention_parent"},
		{name: "idx_releases_retention_terminal"},
		{name: "idx_hook_run_logs_retention_parent"},
		{name: "idx_hook_runs_retention_terminal"},
		{name: "idx_user_sessions_retention_expiry"},
		{name: "idx_runtime_observations_target_period", fragments: []string{"UNIQUE INDEX"}},
		{name: "idx_runtime_observations_cluster_period"},
		{name: "idx_runtime_observations_project_period"},
		{name: "idx_runtime_cpu_cursors_target"},
		{name: "idx_runtime_cpu_cursors_updated_at"},
		{name: "idx_access_tokens_oauth_family_id", fragments: []string{"WHERE (oauth_family_id <> ''::text)"}},
		{name: "idx_oauth_refresh_tokens_family_id"},
		{name: "idx_notification_channels_owner_user_id"},
		{name: "idx_notification_deliveries_event_channel_recipient", fragments: []string{"UNIQUE INDEX"}},
		{name: "idx_notification_deliveries_recipient_user_id"},
		{name: "idx_platform_events_notification_fanout_status"},
		{name: "idx_platform_events_resource_owner_user_id"},
	} {
		var definition string
		if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?`, expected.name).Scan(&definition).Error; err != nil {
			t.Fatalf("read index %s: %v", expected.name, err)
		}
		if definition == "" {
			t.Fatalf("fresh database is missing index %s", expected.name)
		}
		for _, fragment := range expected.fragments {
			if !strings.Contains(definition, fragment) {
				t.Fatalf("index %s is missing %q: %q", expected.name, fragment, definition)
			}
		}
	}
	var aiRunsRetentionIndex string
	if err := db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = 'ai' AND indexname = 'idx_ai_runs_retention_terminal'`).Scan(&aiRunsRetentionIndex).Error; err != nil {
		t.Fatalf("read index ai.idx_ai_runs_retention_terminal: %v", err)
	}
	if aiRunsRetentionIndex == "" || !strings.Contains(aiRunsRetentionIndex, "WHERE (status = ANY") {
		t.Fatalf("fresh database has invalid ai.idx_ai_runs_retention_terminal: %q", aiRunsRetentionIndex)
	}
}

func assertBaselineConstraintsAndDefaults(t *testing.T, db *gorm.DB) {
	t.Helper()

	constraintNames := []string{
		"chk_platform_events_notification_fanout_status",
		"platform_mail_settings_personal_email_cooldown_seconds_range",
		"runtime_clusters_cpu_request_percent_range",
		"runtime_clusters_memory_request_percent_range",
		"runtime_clusters_cpu_limit_percent_range",
		"runtime_clusters_memory_limit_percent_range",
		"runtime_clusters_cpu_policy_order",
		"runtime_clusters_memory_policy_order",
		"runtime_observations_policy_range",
		"runtime_observations_usage_nonnegative",
	}
	var constraintCount int64
	if err := db.Raw(`SELECT count(*)
FROM pg_constraint
WHERE connamespace = current_schema()::regnamespace
  AND conname IN ?`, constraintNames).Scan(&constraintCount).Error; err != nil {
		t.Fatalf("inspect baseline constraints: %v", err)
	}
	if constraintCount != int64(len(constraintNames)) {
		t.Fatalf("baseline constraint count = %d, want %d", constraintCount, len(constraintNames))
	}

	if err := db.Exec(`INSERT INTO runtime_clusters (id, name) VALUES ('rcl_baseline_defaults', 'Baseline Defaults')`).Error; err != nil {
		t.Fatalf("insert runtime cluster with baseline defaults: %v", err)
	}
	var policy struct {
		CPURequestPercent    int
		MemoryRequestPercent int
		CPULimitPercent      int
		MemoryLimitPercent   int
	}
	if err := db.Table("runtime_clusters").Where("id = ?", "rcl_baseline_defaults").Take(&policy).Error; err != nil {
		t.Fatalf("read runtime cluster baseline defaults: %v", err)
	}
	if policy.CPURequestPercent != 10 || policy.MemoryRequestPercent != 25 || policy.CPULimitPercent != 100 || policy.MemoryLimitPercent != 100 {
		t.Fatalf("runtime cluster policy defaults = %#v", policy)
	}
	if err := db.Table("runtime_clusters").Where("id = ?", "rcl_baseline_defaults").Updates(map[string]any{
		"cpu_request_percent": 50,
		"cpu_limit_percent":   40,
	}).Error; err == nil {
		t.Fatal("database accepted a CPU request above its limit")
	}

	if err := db.Exec(`INSERT INTO platform_mail_settings (id) VALUES ('baseline_defaults')`).Error; err != nil {
		t.Fatalf("insert platform mail settings with baseline defaults: %v", err)
	}
	var cooldown int
	if err := db.Table("platform_mail_settings").Select("personal_email_cooldown_seconds").Where("id = ?", "baseline_defaults").Scan(&cooldown).Error; err != nil {
		t.Fatalf("read personal email cooldown default: %v", err)
	}
	if cooldown != 60 {
		t.Fatalf("personal email cooldown default = %d, want 60", cooldown)
	}
	if err := db.Table("platform_mail_settings").Where("id = ?", "baseline_defaults").Update("personal_email_cooldown_seconds", 3601).Error; err == nil {
		t.Fatal("database accepted an out-of-range personal email cooldown")
	}

	if err := db.Exec(`INSERT INTO platform_events (id, type, category, severity, status, occurred_at) VALUES ('evt_baseline', 'build.failed', 'build', 'error', 'failed', now())`).Error; err != nil {
		t.Fatalf("insert baseline platform event: %v", err)
	}
	if err := db.Table("platform_events").Where("id = ?", "evt_baseline").Update("notification_fanout_status", "invalid").Error; err == nil {
		t.Fatal("database accepted an invalid notification fanout status")
	}

	insertDelivery := func(id, recipient string) error {
		return db.Exec(`INSERT INTO notification_deliveries (id, event_id, event_type, channel_id, adapter_kind, recipient_user_id, queued_at) VALUES (?, 'evt_baseline', 'build.failed', 'notification:user-email', 'smtp', ?, now())`, id, recipient).Error
	}
	if err := insertDelivery("ndl_baseline_first", "usr_first"); err != nil {
		t.Fatalf("insert first baseline notification delivery: %v", err)
	}
	if err := insertDelivery("ndl_baseline_second", "usr_second"); err != nil {
		t.Fatalf("insert delivery for another recipient: %v", err)
	}
	if err := insertDelivery("ndl_baseline_duplicate", "usr_first"); err == nil {
		t.Fatal("database accepted a duplicate event, channel, and recipient delivery")
	}
}

func assertBaselineSeedData(t *testing.T, db *gorm.DB) {
	t.Helper()

	var oauthApplicationCount int64
	if err := db.Table("oauth_applications").Count(&oauthApplicationCount).Error; err != nil {
		t.Fatalf("count built-in OAuth applications: %v", err)
	}
	if oauthApplicationCount != 0 {
		t.Fatalf("built-in OAuth application count = %d, want 0", oauthApplicationCount)
	}
	var cliAppCount int64
	if err := db.Table("oauth_applications").Where("id = ?", "oapp_luna_cli").Count(&cliAppCount).Error; err != nil {
		t.Fatalf("check retired Luna CLI OAuth application: %v", err)
	}
	if cliAppCount != 0 {
		t.Fatalf("retired oapp_luna_cli count = %d, want 0", cliAppCount)
	}

	var appConfigCount int64
	if err := db.Table("app_configs").Count(&appConfigCount).Error; err != nil {
		t.Fatalf("count baseline app configs: %v", err)
	}
	if appConfigCount != 1 {
		t.Fatalf("baseline app config count = %d, want 1", appConfigCount)
	}
	var aiAccessMode string
	if err := db.Table("app_configs").Select("value").Where("key = ?", "ai.access.mode").Scan(&aiAccessMode).Error; err != nil {
		t.Fatalf("read default AI access mode: %v", err)
	}
	if aiAccessMode != "all_authenticated" {
		t.Fatalf("default AI access mode = %q, want all_authenticated", aiAccessMode)
	}

	type billingRateSeed struct {
		Meter          string
		Unit           string
		CreditsPerUnit string
		Enabled        bool
		Description    string
	}
	var rates []billingRateSeed
	if err := db.Table("billing_rate_rules").Select("meter, unit, credits_per_unit::text AS credits_per_unit, enabled, description").Order("meter ASC").Scan(&rates).Error; err != nil {
		t.Fatalf("read default billing rates: %v", err)
	}
	wantRates := []billingRateSeed{
		{Meter: "build.cpu_vcpu_minute", Unit: "vcpu_minute", CreditsPerUnit: "10.00000000", Enabled: true, Description: "Build CPU usage"},
		{Meter: "build.memory_gib_minute", Unit: "gib_minute", CreditsPerUnit: "2.00000000", Enabled: true, Description: "Build memory usage"},
		{Meter: "gateway.egress_gib", Unit: "gib", CreditsPerUnit: "1.00000000", Enabled: true, Description: "Gateway response egress traffic"},
		{Meter: "gateway.requests_1000", Unit: "1000_requests", CreditsPerUnit: "0.00000000", Enabled: false, Description: "Gateway request count"},
		{Meter: "runtime.cpu_vcpu_hour", Unit: "vcpu_hour", CreditsPerUnit: "30.00000000", Enabled: true, Description: "Runtime CPU usage"},
		{Meter: "runtime.memory_gib_hour", Unit: "gib_hour", CreditsPerUnit: "6.00000000", Enabled: true, Description: "Runtime memory usage"},
		{Meter: "storage.gib_day", Unit: "gib_day", CreditsPerUnit: "1.00000000", Enabled: true, Description: "Persistent storage usage"},
		{Meter: "storage.transfer_gib", Unit: "gib", CreditsPerUnit: "0.00000000", Enabled: false, Description: "Volume transfer bytes"},
	}
	if len(rates) != len(wantRates) {
		t.Fatalf("default billing rate count = %d, want %d", len(rates), len(wantRates))
	}
	for index := range wantRates {
		if rates[index] != wantRates[index] {
			t.Fatalf("default billing rate %d = %#v, want %#v", index, rates[index], wantRates[index])
		}
	}
}

func assertSlimmingMigrationRemovals(t *testing.T, db *gorm.DB) {
	t.Helper()

	for _, obsolete := range []struct {
		table  string
		column string
	}{
		{table: "projects", column: "namespace_strategy"},
		{table: "runtime_clusters", column: "type"},
		{table: "runtime_clusters", column: "gateway_provider"},
		{table: "runtime_clusters", column: "gateway_root_domain"},
		{table: "deployment_targets", column: "environment_id"},
		{table: "gateway_routes", column: "environment_id"},
		{table: "hook_runs", column: "environment_id"},
		{table: "releases", column: "environment_id"},
		{table: "deployment_targets", column: "build_labels"},
		{table: "build_runs", column: "build_labels"},
		{table: "build_runs", column: "cache_config"},
		{table: "build_runs", column: "cpu_core_seconds"},
		{table: "build_runs", column: "memory_mb_seconds"},
		{table: "build_runs", column: "credit_cost"},
		{table: "build_jobs", column: "type"},
		{table: "build_jobs", column: "builder_id"},
		{table: "build_jobs", column: "lease_token"},
		{table: "build_jobs", column: "lease_until"},
		{table: "build_jobs", column: "last_heartbeat_at"},
		{table: "users", column: "interface_style"},
	} {
		if db.Migrator().HasColumn(obsolete.table, obsolete.column) {
			t.Fatalf("fresh database contains slimming-migration column %s.%s", obsolete.table, obsolete.column)
		}
	}

	for _, obsolete := range []struct {
		table string
		name  string
	}{
		{table: "deployment_targets", name: "idx_deployment_targets_app_env_name_active"},
		{table: "deployment_targets", name: "idx_deployment_targets_environment_id"},
		{table: "gateway_routes", name: "idx_gateway_routes_environment_id"},
		{table: "hook_runs", name: "idx_hook_runs_environment_id"},
		{table: "releases", name: "idx_releases_environment_id"},
		{table: "build_jobs", name: "idx_build_jobs_builder_id"},
		{table: "build_jobs", name: "idx_build_jobs_lease_token"},
		{table: "build_jobs", name: "idx_build_jobs_lease_until"},
		{table: "build_jobs", name: "idx_build_jobs_last_heartbeat_at"},
	} {
		if db.Migrator().HasIndex(obsolete.table, obsolete.name) {
			t.Fatalf("fresh database contains slimming-migration index %s", obsolete.name)
		}
	}

	obsoleteConfigKeys := []string{
		"gateway.rootDomain",
		"gateway.publicScheme",
		"billing.freeQuotaCredits",
		"billing.overdueGracePeriodHours",
		"billing.allowNegativeBalance",
		"ai.runtime.context_input_k_tokens",
		"ai.context.summary_input_k_tokens",
	}
	var obsoleteConfigCount int64
	if err := db.Table("app_configs").Where("key IN ?", obsoleteConfigKeys).Count(&obsoleteConfigCount).Error; err != nil {
		t.Fatalf("count obsolete app configs: %v", err)
	}
	if obsoleteConfigCount != 0 {
		t.Fatalf("fresh database contains %d obsolete app configs", obsoleteConfigCount)
	}
}

func assertStableModelMigrationCoverage(t *testing.T, db *gorm.DB) {
	t.Helper()

	models := []any{
		&model.User{},
		&model.UserSession{},
		&model.OAuthApplication{},
		&model.OAuthGrant{},
		&model.OAuthAuthorizationCode{},
		&model.OAuthRefreshToken{},
		&model.AuthProvider{},
		&model.ExternalIdentity{},
		&model.AuthAdmissionPolicy{},
		&model.AuthRegistrationSettings{},
		&model.PlatformMailSettings{},
		&model.EmailRegistrationChallenge{},
		&model.UserNotificationPreference{},
		&model.Project{},
		&model.ProjectMember{},
		&model.ProjectPin{},
		&model.ProjectVolumeQuotaUsage{},
		&model.ProjectVolumeQuotaReservation{},
		&model.UserWallet{},
		&model.ProjectHookConfig{},
		&model.HookRun{},
		&model.HookRunLog{},
		&model.AccessToken{},
		&model.AuditLog{},
		&model.SecretValue{},
		&model.ScopedResourceProjectBinding{},
		&model.Application{},
		&model.RetainedVolume{},
		&model.ServiceBinding{},
		&model.ProjectTopologyEdge{},
		&model.AppTemplateInstallation{},
		&model.AppTemplateInstallationComponent{},
		&model.PlatformAppTemplate{},
		&model.SystemComponentInstallation{},
		&model.GitProvider{},
		&model.GitAccount{},
		&model.RepositoryBinding{},
		&model.ArtifactRegistry{},
		&model.RegistryCredential{},
		&model.ContainerImage{},
		&model.DeploymentTargetHookBinding{},
		&model.BuildVariableSet{},
		&model.BuildEnvironmentConfig{},
		&model.BuildRun{},
		&model.BuildJob{},
		&model.BuildLog{},
		&model.BillingRateRule{},
		&model.BillingUsageRecord{},
		&model.BillingLedgerEntry{},
		&model.RuntimeCluster{},
		&model.RuntimeObservation{},
		&model.RuntimeCPUCursor{},
		&model.Release{},
		&model.ReleaseLog{},
		&model.ProjectRuntimeConfigSet{},
		&model.DeploymentTarget{},
		&model.GatewayRoute{},
		&model.NotificationChannel{},
		&model.NotificationTemplate{},
		&model.NotificationRule{},
		&model.NotificationDelivery{},
		&model.RuntimeAlertIncident{},
		&model.PlatformEvent{},
		&model.InboxActionRequest{},
		&model.InboxMessage{},
		&model.AppConfig{},
	}

	for _, value := range models {
		parsed, err := schema.Parse(value, &sync.Map{}, db.NamingStrategy)
		if err != nil {
			t.Fatalf("parse model schema %T: %v", value, err)
		}
		if !db.Migrator().HasTable(value) {
			t.Errorf("versioned migrations are missing table %s for %T", parsed.Table, value)
			continue
		}
		for _, field := range parsed.Fields {
			if field.DBName == "" || field.IgnoreMigration {
				continue
			}
			if !db.Migrator().HasColumn(value, field.DBName) {
				t.Errorf("versioned migrations are missing column %s.%s for %T", parsed.Table, field.DBName, value)
			}
		}
	}
}

func assertDirtyMigrationFailsClosed(t *testing.T, db *gorm.DB) {
	t.Helper()

	if err := db.Exec(`UPDATE schema_migrations SET dirty = true`).Error; err != nil {
		t.Fatalf("mark migration state dirty: %v", err)
	}
	err := MigrateContext(context.Background(), db)
	var dirtyErr migrate.ErrDirty
	if !errors.As(err, &dirtyErr) {
		t.Fatalf("migration with dirty state error = %v, want migrate.ErrDirty", err)
	}
}

// previousMigrationVersion 读取嵌入迁移中紧邻的上一版本；迁移编号允许不连续。
func previousMigrationVersion(t *testing.T, version uint) uint {
	t.Helper()
	sourceDriver, err := iofs.New(sqlmigrations.FS, ".")
	if err != nil {
		t.Fatalf("open embedded migrations: %v", err)
	}
	defer func() { _ = sourceDriver.Close() }()
	previous, err := sourceDriver.Prev(version)
	if err != nil {
		t.Fatalf("read migration before %d: %v", version, err)
	}
	return previous
}

func openTestMigrationRunner(t *testing.T, db *gorm.DB) *migrate.Migrate {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("open migration test SQL database: %v", err)
	}
	sourceDriver, err := iofs.New(sqlmigrations.FS, ".")
	if err != nil {
		t.Fatalf("open embedded migrations: %v", err)
	}
	databaseDriver, err := migratepostgres.WithInstance(sqlDB, &migratepostgres.Config{})
	if err != nil {
		t.Fatalf("open migration test database driver: %v", err)
	}
	runner, err := migrate.NewWithInstance("iofs", sourceDriver, "postgres", databaseDriver)
	if err != nil {
		t.Fatalf("create migration test runner: %v", err)
	}
	return runner
}

func assertRunnerMigrationVersion(t *testing.T, runner *migrate.Migrate, expected uint) {
	t.Helper()
	version, dirty, err := runner.Version()
	if err != nil {
		t.Fatalf("read migration version: %v", err)
	}
	if version != expected || dirty {
		t.Fatalf("migration version = %d dirty=%t, want %d clean", version, dirty, expected)
	}
}

func assertActiveDeploymentStageUniqueness(t *testing.T, db *gorm.DB) {
	t.Helper()
	now := time.Now()
	if err := db.Exec(`INSERT INTO projects (id, identifier, kubernetes_namespace, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"prj_stage_test", "stage-test", "luna-stage-test", "Stage Test", now, now).Error; err != nil {
		t.Fatalf("insert stage test project: %v", err)
	}
	if err := db.Exec(`INSERT INTO applications (id, project_id, identifier, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"app_stage_test", "prj_stage_test", "api", "API", now, now).Error; err != nil {
		t.Fatalf("insert stage test application: %v", err)
	}
	insertTarget := func(id string) error {
		return db.Exec(`INSERT INTO deployment_targets (id, project_id, application_id, name, stage, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, "prj_stage_test", "app_stage_test", id, "prod", now, now).Error
	}
	if err := insertTarget("dplt_stage_first"); err != nil {
		t.Fatalf("insert first active deployment stage: %v", err)
	}
	if err := insertTarget("dplt_stage_duplicate"); err == nil {
		t.Fatal("duplicate active deployment stage unexpectedly succeeded")
	}
	if err := db.Exec(`UPDATE deployment_targets SET deleted_at = ? WHERE id = ?`, now, "dplt_stage_first").Error; err != nil {
		t.Fatalf("soft delete first deployment stage: %v", err)
	}
	if err := insertTarget("dplt_stage_reused"); err != nil {
		t.Fatalf("reuse deployment stage after soft deletion: %v", err)
	}
}

// assertRuntimeEnvConflictMigrationRoundTrip 验证 000106 在 up/down/reapply 下按“密钥优先”清理同名普通项，
// 只在审计中记录名称与数量，并能由 down 完整恢复。
func assertRuntimeObservationRenderPolicyMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	nullablePolicyColumns := func() int64 {
		var count int64
		if err := db.Raw(`SELECT count(*) FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'runtime_observations' AND is_nullable = 'YES'
			  AND column_name IN ('cpu_request_percent', 'memory_request_percent', 'cpu_limit_percent', 'memory_limit_percent')`).Scan(&count).Error; err != nil {
			t.Fatalf("inspect runtime observation policy columns: %v", err)
		}
		return count
	}
	completenessConstraints := func() int64 {
		var count int64
		if err := db.Raw(`SELECT count(*) FROM pg_constraint
			WHERE connamespace = current_schema()::regnamespace AND conname = 'runtime_observations_policy_complete'`).Scan(&count).Error; err != nil {
			t.Fatalf("inspect runtime observation policy constraint: %v", err)
		}
		return count
	}
	for _, test := range []struct {
		name           string
		step           func() error
		wantNullable   int64
		wantConstraint int64
	}{
		{name: "latest records an optional render policy", step: func() error { return nil }, wantNullable: 4, wantConstraint: 1},
		{name: "rollback restores required policy columns", step: func() error { return runner.Migrate(previousMigrationVersion(t, 113)) }, wantNullable: 0, wantConstraint: 0},
		{name: "reapply", step: func() error { return runner.Migrate(latestMigrationVersion) }, wantNullable: 4, wantConstraint: 1},
	} {
		if err := test.step(); err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if got := nullablePolicyColumns(); got != test.wantNullable {
			t.Fatalf("%s: nullable policy columns = %d, want %d", test.name, got, test.wantNullable)
		}
		if got := completenessConstraints(); got != test.wantConstraint {
			t.Fatalf("%s: policy completeness constraints = %d, want %d", test.name, got, test.wantConstraint)
		}
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)
}

func assertThemeSimplificationMigration(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const themeVersion = 110
	if err := runner.Migrate(themeVersion - 1); err != nil {
		t.Fatalf("roll back to version before theme simplification: %v", err)
	}
	seed := []string{
		`INSERT INTO users (id, email, name, brand_color_preset, interface_style, created_at, updated_at) VALUES
			('usr_theme_removed', 'theme-removed@example.test', 'Removed', 'aurora', 'minimal', now(), now()),
			('usr_theme_kept', 'theme-kept@example.test', 'Kept', 'teal', 'themed', now(), now()),
			('usr_theme_inherit', 'theme-inherit@example.test', 'Inherit', '', '', now(), now())`,
		`INSERT INTO app_configs (key, value, updated_at) VALUES ('site.brandColorPreset', 'lime', now()), ('site.minimalModeDefault', 'true', now())`,
	}
	for _, statement := range seed {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("seed theme simplification fixture: %v", err)
		}
	}

	if err := runner.Migrate(themeVersion); err != nil {
		t.Fatalf("apply theme simplification migration: %v", err)
	}
	presets := map[string]string{}
	var rows []struct {
		ID               string
		BrandColorPreset string
	}
	if err := db.Raw(`SELECT id, brand_color_preset FROM users WHERE id LIKE 'usr_theme_%'`).Scan(&rows).Error; err != nil {
		t.Fatalf("read migrated user presets: %v", err)
	}
	for _, row := range rows {
		presets[row.ID] = row.BrandColorPreset
	}
	if presets["usr_theme_removed"] != "" || presets["usr_theme_kept"] != "teal" || presets["usr_theme_inherit"] != "" {
		t.Fatalf("migrated user presets = %#v, want removed preset reset and catalog preset kept", presets)
	}
	var sitePreset string
	if err := db.Raw(`SELECT value FROM app_configs WHERE key = 'site.brandColorPreset'`).Scan(&sitePreset).Error; err != nil {
		t.Fatalf("read migrated site preset: %v", err)
	}
	if sitePreset != "blue" {
		t.Fatalf("migrated site preset = %q, want blue", sitePreset)
	}
	var minimalModeRows int64
	if err := db.Raw(`SELECT count(*) FROM app_configs WHERE key = 'site.minimalModeDefault'`).Scan(&minimalModeRows).Error; err != nil {
		t.Fatalf("count minimal mode config: %v", err)
	}
	if minimalModeRows != 0 {
		t.Fatalf("site.minimalModeDefault rows = %d, want 0", minimalModeRows)
	}
	if db.Migrator().HasColumn("users", "interface_style") {
		t.Fatal("theme simplification retained users.interface_style")
	}

	if err := runner.Steps(-1); err != nil {
		t.Fatalf("roll back theme simplification migration: %v", err)
	}
	if !db.Migrator().HasColumn("users", "interface_style") {
		t.Fatal("theme simplification rollback did not restore users.interface_style")
	}
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after theme simplification round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)

	cleanup := []string{
		`DELETE FROM users WHERE id LIKE 'usr_theme_%'`,
		`DELETE FROM app_configs WHERE key = 'site.brandColorPreset'`,
	}
	for _, statement := range cleanup {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("clean theme simplification fixture: %v", err)
		}
	}
}

func assertRuntimeEnvConflictMigrationRoundTrip(t *testing.T, db *gorm.DB, runner *migrate.Migrate) {
	t.Helper()
	const uniquenessVersion = 106
	if err := runner.Migrate(uniquenessVersion - 1); err != nil {
		t.Fatalf("roll back to version before runtime env uniqueness: %v", err)
	}
	now := time.Now()
	seed := []string{
		`INSERT INTO projects (id, identifier, kubernetes_namespace, name, created_at, updated_at) VALUES ('prj_env_conflict', 'env-conflict', 'luna-env-conflict', 'Env Conflict', $1, $1)`,
		`INSERT INTO applications (id, project_id, identifier, name, created_at, updated_at) VALUES ('app_env_conflict', 'prj_env_conflict', 'api', 'API', $1, $1)`,
		`INSERT INTO deployment_targets (id, project_id, application_id, name, stage, kubernetes_name, env_vars, secret_refs, created_at, updated_at) VALUES
			('dt_env_conflict', 'prj_env_conflict', 'app_env_conflict', 'conflict', 'dev', 'api-dev', '{"LOG_LEVEL":"info","TOKEN":"shadowed"}', '{"TOKEN":"sec_ref"}', $1, $1),
			('dt_env_clean', 'prj_env_conflict', 'app_env_conflict', 'clean', 'test', 'api-test', '{"LOG_LEVEL":"debug"}', '{"API_KEY":"sec_ref_2"}', $1, $1),
			('dt_env_empty', 'prj_env_conflict', 'app_env_conflict', 'empty', 'staging', 'api-staging', '', '', $1, $1),
			('dt_env_legacy', 'prj_env_conflict', 'app_env_conflict', 'legacy', 'prod', 'api-prod', 'not-json', '{"TOKEN":"sec_ref_3"}', $1, $1)`,
		`INSERT INTO project_runtime_config_sets (id, project_id, name, env_vars, secret_refs, created_at, updated_at) VALUES
			('prcs_env_conflict', 'prj_env_conflict', 'shared', '{"DB_PASSWORD":"shadowed","REGION":"cn"}', '{"DB_PASSWORD":"sec_ref_4"}', $1, $1)`,
	}
	for _, statement := range seed {
		if err := db.Exec(statement, now).Error; err != nil {
			t.Fatalf("seed runtime env conflict fixture: %v", err)
		}
	}
	envVars := func(table, id string) string {
		var value string
		if err := db.Raw(`SELECT env_vars FROM `+table+` WHERE id = ?`, id).Scan(&value).Error; err != nil {
			t.Fatalf("read %s env vars: %v", id, err)
		}
		return value
	}
	auditCount := func() int64 {
		var count int64
		if err := db.Raw(`SELECT count(*) FROM audit_logs WHERE action LIKE '%.runtime_env.conflict_resolved'`).Scan(&count).Error; err != nil {
			t.Fatalf("count runtime env conflict audits: %v", err)
		}
		return count
	}
	assertMigrated := func() {
		t.Helper()
		if got := envVars("deployment_targets", "dt_env_conflict"); got != `{"LOG_LEVEL": "info"}` {
			t.Fatalf("conflicting target env vars = %q, want TOKEN removed", got)
		}
		if got := envVars("project_runtime_config_sets", "prcs_env_conflict"); got != `{"REGION": "cn"}` {
			t.Fatalf("conflicting config set env vars = %q, want DB_PASSWORD removed", got)
		}
		if got := envVars("deployment_targets", "dt_env_clean"); got != `{"LOG_LEVEL":"debug"}` {
			t.Fatalf("clean target env vars changed to %q", got)
		}
		if got := envVars("deployment_targets", "dt_env_legacy"); got != "not-json" {
			t.Fatalf("unparsable target env vars changed to %q", got)
		}
		if got := auditCount(); got != 2 {
			t.Fatalf("runtime env conflict audits = %d, want 2", got)
		}
		var metadata string
		if err := db.Raw(`SELECT metadata::text FROM audit_logs WHERE action = 'deployment_target.runtime_env.conflict_resolved' AND resource = 'dt_env_conflict'`).Scan(&metadata).Error; err != nil {
			t.Fatalf("read conflict audit metadata: %v", err)
		}
		if metadata != `{"keys": ["TOKEN"], "count": 1}` || strings.Contains(metadata, "shadowed") {
			t.Fatalf("conflict audit metadata = %q, want key names and count only", metadata)
		}
	}

	if err := runner.Migrate(uniquenessVersion); err != nil {
		t.Fatalf("apply runtime env uniqueness migration: %v", err)
	}
	assertMigrated()

	if err := runner.Steps(-1); err != nil {
		t.Fatalf("roll back runtime env uniqueness migration: %v", err)
	}
	if got := envVars("deployment_targets", "dt_env_conflict"); got != `{"TOKEN": "shadowed", "LOG_LEVEL": "info"}` {
		t.Fatalf("restored target env vars = %q, want TOKEN restored", got)
	}
	if got := envVars("project_runtime_config_sets", "prcs_env_conflict"); got != `{"REGION": "cn", "DB_PASSWORD": "shadowed"}` {
		t.Fatalf("restored config set env vars = %q, want DB_PASSWORD restored", got)
	}
	if got := auditCount(); got != 0 {
		t.Fatalf("runtime env conflict audits after down = %d, want 0", got)
	}
	if db.Migrator().HasTable("runtime_env_conflict_backups") {
		t.Fatal("down migration retained runtime_env_conflict_backups")
	}

	if err := runner.Migrate(uniquenessVersion); err != nil {
		t.Fatalf("reapply runtime env uniqueness migration: %v", err)
	}
	assertMigrated()
	if err := runner.Migrate(latestMigrationVersion); err != nil {
		t.Fatalf("restore latest migrations after runtime env uniqueness round trip: %v", err)
	}
	assertRunnerMigrationVersion(t, runner, latestMigrationVersion)

	cleanup := []string{
		`DELETE FROM audit_logs WHERE action LIKE '%.runtime_env.conflict_resolved'`,
		`DELETE FROM runtime_env_conflict_backups`,
		`DELETE FROM project_runtime_config_sets WHERE project_id = 'prj_env_conflict'`,
		`DELETE FROM deployment_targets WHERE project_id = 'prj_env_conflict'`,
		`DELETE FROM applications WHERE project_id = 'prj_env_conflict'`,
		`DELETE FROM projects WHERE id = 'prj_env_conflict'`,
	}
	for _, statement := range cleanup {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("clean runtime env conflict fixture: %v", err)
		}
	}
}
