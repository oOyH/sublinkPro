package scheduler

import (
	"reflect"
	"testing"

	"sublink/database"
	"sublink/internal/testutil"
	"sublink/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestResolveNodeDialerChainHandlesMultiHopCyclesAndGroups(t *testing.T) {
	oldDB, oldDialect, oldInitialized := database.DB, database.Dialect, database.IsInitialized
	db, err := gorm.Open(sqlite.Open(testutil.UniqueMemoryDSN(t, "speedtest_dialer_test")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.AutoMigrate(&models.Node{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	database.DB = db
	database.Dialect = database.DialectSQLite
	database.IsInitialized = false
	if err := models.InitNodeCache(); err != nil {
		t.Fatalf("init node cache: %v", err)
	}
	t.Cleanup(func() {
		database.DB, database.Dialect, database.IsInitialized = oldDB, oldDialect, oldInitialized
		testutil.CloseDB(t, db)
	})

	entry := models.Node{Name: "Entry-A", LinkName: "Entry-A-Raw", Link: "socks5://127.0.0.1:10001#Entry-A"}
	mid := models.Node{Name: "Mid-B", LinkName: "Mid-B-Raw", Link: "socks5://127.0.0.1:10002#Mid-B", DialerProxyName: "Entry-A-Raw"}
	landing := models.Node{Name: "Landing-C", LinkName: "Landing-C", Link: "socks5://127.0.0.1:10003#Landing-C", DialerProxyName: "Mid-B"}
	cycleA := models.Node{Name: "Cycle-1", LinkName: "Cycle-1", Link: "socks5://127.0.0.1:10004#Cycle-1", DialerProxyName: "Cycle-2"}
	cycleB := models.Node{Name: "Cycle-2", LinkName: "Cycle-2", Link: "socks5://127.0.0.1:10005#Cycle-2", DialerProxyName: "Cycle-1"}
	groupRef := models.Node{Name: "Group-Node", LinkName: "Group-Node", Link: "socks5://127.0.0.1:10006#Group-Node", DialerProxyName: "🚀 节点选择"}

	for _, n := range []*models.Node{&entry, &mid, &landing, &cycleA, &cycleB, &groupRef} {
		if err := n.Add(); err != nil {
			t.Fatalf("add node %s: %v", n.Name, err)
		}
	}

	gotChain := resolveNodeDialerChain(landing)
	wantChain := []string{entry.Link, mid.Link}
	if !reflect.DeepEqual(gotChain, wantChain) {
		t.Fatalf("dialer chain = %v, want %v", gotChain, wantChain)
	}

	if cycleChain := resolveNodeDialerChain(cycleA); cycleChain != nil {
		t.Fatalf("cyclic dialer chain should return nil, got %v", cycleChain)
	}
	if groupChain := resolveNodeDialerChain(groupRef); groupChain != nil {
		t.Fatalf("policy-group dialer should fallback to nil, got %v", groupChain)
	}
}
