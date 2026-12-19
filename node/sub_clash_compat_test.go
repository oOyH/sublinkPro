package node

import (
	"context"
	"strings"
	"testing"

	"sublink/database"
	"sublink/internal/testutil"
	"sublink/models"
	"sublink/node/protocol"

	"github.com/glebarez/sqlite"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

func TestClashConfigAcceptsQuotedBooleansAndRetainsClashExtra(t *testing.T) {
	const source = `proxies:
  - name: quoted-bool-node
    type: trojan
    server: edge.example.com
    port: 443
    password: fixture
    tls: "true"
    skip-cert-verify: 'false'
    udp: 'true'
    smux:
      enabled: true
      protocol: h2mux
`
	var config ClashConfig
	if err := yaml.Unmarshal([]byte(source), &config); err != nil {
		t.Fatalf("parse Clash YAML: %v", err)
	}
	if len(config.Proxies) != 1 {
		t.Fatalf("proxy count = %d, want 1", len(config.Proxies))
	}
	proxy := config.Proxies[0]
	if !proxy.Tls || proxy.Skip_cert_verify || !proxy.Udp {
		t.Fatalf("quoted booleans decoded incorrectly: tls=%v skip=%v udp=%v", proxy.Tls, proxy.Skip_cert_verify, proxy.Udp)
	}
	extra, err := protocol.EncodeClashExtra(proxy)
	if err != nil {
		t.Fatalf("encode Clash extra: %v", err)
	}
	if !strings.Contains(extra, "smux:") {
		t.Fatalf("unknown Clash attribute not retained: %q", extra)
	}
	storedLink := GenerateProxyLink(proxy)
	if storedLink == "" || strings.Contains(storedLink, "smux") {
		t.Fatalf("stored node link should not contain retained Clash attributes: %q", storedLink)
	}
}

func TestScheduleClashToNodeLinksUpdatesClashExtraInPlacePreservingNodeID(t *testing.T) {
	oldDB, oldDialect, oldInitialized := database.DB, database.Dialect, database.IsInitialized
	db, err := gorm.Open(sqlite.Open(testutil.UniqueMemoryDSN(t, "sub_clash_extra_inplace")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.AutoMigrate(&models.Node{}, &models.Airport{}, &models.SystemSetting{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	if err := db.Exec("CREATE TABLE IF NOT EXISTS subcription_nodes (node_id INTEGER)").Error; err != nil {
		t.Fatalf("create subcription_nodes: %v", err)
	}
	database.DB = db
	database.Dialect = database.DialectSQLite
	database.IsInitialized = false
	if err := models.InitNodeCache(); err != nil {
		t.Fatalf("init node cache: %v", err)
	}
	if err := models.InitAirportCache(); err != nil {
		t.Fatalf("init airport cache: %v", err)
	}
	t.Cleanup(func() {
		database.DB, database.Dialect, database.IsInitialized = oldDB, oldDialect, oldInitialized
		testutil.CloseDB(t, db)
	})

	airport := models.Airport{Name: "test-airport", URL: "https://example.com/sub"}
	if err := airport.Add(); err != nil {
		t.Fatalf("add airport: %v", err)
	}

	var cfg1 ClashConfig
	if err := yaml.Unmarshal([]byte(`proxies:
  - name: HK-01
    type: trojan
    server: edge.example.com
    port: 443
    password: fixture
`), &cfg1); err != nil {
		t.Fatalf("unmarshal v1: %v", err)
	}
	if err := scheduleClashToNodeLinks(context.Background(), airport.ID, cfg1.Proxies, airport.Name, nil, nil); err != nil {
		t.Fatalf("sync v1 failed: %v", err)
	}

	nodesV1, err := models.ListBySourceID(airport.ID)
	if err != nil || len(nodesV1) != 1 {
		t.Fatalf("expected 1 node after v1, got %d err=%v", len(nodesV1), err)
	}
	originalID := nodesV1[0].ID
	if err := database.DB.Exec("INSERT INTO subcription_nodes (node_id) VALUES (?)", originalID).Error; err != nil {
		t.Fatalf("bind subscription node: %v", err)
	}

	// 上游仅新增 smux（ClashExtra）并微调名称，核心连接参数未变
	var cfg2 ClashConfig
	if err := yaml.Unmarshal([]byte(`proxies:
  - name: HK-01-SMUX
    type: trojan
    server: edge.example.com
    port: 443
    password: fixture
    smux:
      enabled: true
      protocol: h2mux
`), &cfg2); err != nil {
		t.Fatalf("unmarshal v2: %v", err)
	}
	if err := scheduleClashToNodeLinks(context.Background(), airport.ID, cfg2.Proxies, airport.Name, nil, nil); err != nil {
		t.Fatalf("sync v2 failed: %v", err)
	}

	nodesV2, err := models.ListBySourceID(airport.ID)
	if err != nil || len(nodesV2) != 1 {
		t.Fatalf("expected 1 node after v2, got %d err=%v", len(nodesV2), err)
	}
	if nodesV2[0].ID != originalID {
		t.Fatalf("node ID changed from %d to %d on ClashExtra-only update", originalID, nodesV2[0].ID)
	}
	if !strings.Contains(nodesV2[0].ClashExtra, "smux:") || nodesV2[0].Name != "HK-01-SMUX" {
		t.Fatalf("expected updated ClashExtra and name, got %+v", nodesV2[0])
	}
	var boundCount int64
	if err := database.DB.Table("subcription_nodes").Where("node_id = ?", originalID).Count(&boundCount).Error; err != nil || boundCount != 1 {
		t.Fatalf("subscription binding lost after ClashExtra update: count=%d err=%v", boundCount, err)
	}
}
