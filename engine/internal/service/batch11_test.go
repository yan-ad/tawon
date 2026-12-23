package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestParseSSHConfigHosts(t *testing.T) {
	sample := `
# Production Bastion
Host prod-bastion
    HostName 203.0.113.10
    Port 2222
    User deploy
    IdentityFile ~/.ssh/id_ed25519

Host prod-db-jump
    HostName 10.0.1.25
    User dbadmin
    ProxyJump prod-bastion

Host *
    ServerAliveInterval 60
`
	hosts := service.ParseSSHConfig(strings.NewReader(sample))
	if len(hosts) != 2 {
		t.Fatalf("expected 2 concrete SSH hosts, got %d: %+v", len(hosts), hosts)
	}
	if hosts[0].Alias != "prod-bastion" || hosts[0].Port != 2222 || hosts[0].User != "deploy" {
		t.Fatalf("unexpected first host: %+v", hosts[0])
	}
	if hosts[1].Alias != "prod-db-jump" || hosts[1].ProxyJump != "prod-bastion" {
		t.Fatalf("unexpected second host: %+v", hosts[1])
	}
}

func TestImportDBeaverAndNavicatProfiles(t *testing.T) {
	svc, _, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	dbeaverJSON := `{
		"connections": {
			"pg-prod": {
				"provider": "postgresql",
				"driver": "postgres-jdbc",
				"name": "Analytics PG",
				"folder": "Production",
				"read-only": true,
				"configuration": {
					"host": "pg.internal",
					"port": "5432",
					"database": "warehouse",
					"user": "analyst"
				}
			}
		}
	}`
	resDB, err := svc.ImportExternalProfiles(ctx, dbeaverJSON, "auto")
	if err != nil {
		t.Fatalf("ImportExternalProfiles dbeaver: %v", err)
	}
	if resDB.Format != "dbeaver" || resDB.Imported != 1 || resDB.Connections[0].Engine != types.EnginePostgres || !resDB.Connections[0].ReadOnly {
		t.Fatalf("unexpected DBeaver import result: %+v", resDB)
	}

	navicatXML := `<?xml version="1.0" encoding="UTF-8"?>
<Connections Ver="1.1">
  <Connection ConnectionName="Billing MySQL" ConnType="MYSQL" Host="10.0.0.8" Port="3306" Database="billing" UserName="root" SSH="true" SSH_Host="bastion.local" SSH_Port="22" SSH_UserName="ops" SSL="true" />
</Connections>`
	resNav, err := svc.ImportExternalProfiles(ctx, navicatXML, "auto")
	if err != nil {
		t.Fatalf("ImportExternalProfiles navicat: %v", err)
	}
	if resNav.Format != "navicat" || resNav.Imported != 1 || resNav.Connections[0].Engine != types.EngineMySQL || resNav.Connections[0].SSH == nil || !resNav.Connections[0].SSH.Enabled {
		t.Fatalf("unexpected Navicat import result: %+v", resNav)
	}
}

func TestEncryptedVaultExportImportAndWrongPassphrase(t *testing.T) {
	svc, _, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	_, err := svc.SaveQuery(ctx, types.SavedQuery{
		Name: "Top Customers",
		SQL:  "SELECT * FROM members LIMIT 10;",
	})
	if err != nil {
		t.Fatalf("SaveSavedQuery: %v", err)
	}
	_, err = svc.SaveWorkspaceSettings(ctx, types.WorkspaceSettings{
		EditorFontSize:   15,
		DefaultRowLimit:  1000,
		NullDisplayLabel: "∅",
	})
	if err != nil {
		t.Fatalf("SaveWorkspaceSettings: %v", err)
	}

	vaultJSON, err := svc.ExportEncryptedVault(ctx, "super-secret-passphrase")
	if err != nil {
		t.Fatalf("ExportEncryptedVault: %v", err)
	}
	if strings.Contains(vaultJSON, "Top Customers") {
		t.Fatalf("vault payload leaked plaintext snippet name!")
	}

	// Wrong passphrase must fail cleanly
	if _, err := svc.ImportEncryptedVault(ctx, vaultJSON, "wrong-password"); err == nil {
		t.Fatalf("expected error with wrong vault passphrase")
	}

	// Correct passphrase restores into a fresh service
	svc2, _, _ := setupBatch5Service(t, false)
	restored, err := svc2.ImportEncryptedVault(ctx, vaultJSON, "super-secret-passphrase")
	if err != nil {
		t.Fatalf("ImportEncryptedVault: %v", err)
	}
	if restored.ConnectionsImported < 1 || restored.SnippetsImported != 1 || !restored.SettingsRestored {
		t.Fatalf("unexpected restored vault stats: %+v", restored)
	}
	settings2, _ := svc2.GetWorkspaceSettings(ctx)
	if settings2.EditorFontSize != 15 || settings2.NullDisplayLabel != "∅" {
		t.Fatalf("settings not restored: %+v", settings2)
	}
}

func TestParseTawonDeepLink(t *testing.T) {
	svc, _, _ := setupBatch5Service(t, false)
	cfg, err := svc.ParseConnectionURI("tawon://connect?engine=postgres&host=db.prod.local&port=5433&db=core&user=readonly&env=prod&readonly=true&tls=true")
	if err != nil {
		t.Fatalf("ParseConnectionURI tawon://: %v", err)
	}
	if cfg.Engine != types.EnginePostgres || cfg.Port != 5433 || cfg.Environment != types.EnvProduction || !cfg.ReadOnly || cfg.TLS == nil || !cfg.TLS.Enabled {
		t.Fatalf("unexpected deep link config: %+v", cfg)
	}
}
