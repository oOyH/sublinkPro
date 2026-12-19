package models

import (
	"context"
	"testing"

	"sublink/database"
	"sublink/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupNodeSyncTestDB(t *testing.T) {
	t.Helper()

	oldDB := database.DB
	oldDialect := database.Dialect
	oldInitialized := database.IsInitialized

	db, err := gorm.Open(sqlite.Open(testutil.UniqueMemoryDSN(t, "node_sync_test")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.AutoMigrate(&Node{}); err != nil {
		t.Fatalf("auto migrate nodes: %v", err)
	}
	if err := db.Exec("CREATE TABLE IF NOT EXISTS subcription_nodes (node_id INTEGER)").Error; err != nil {
		t.Fatalf("create subscription node table: %v", err)
	}

	database.DB = db
	database.Dialect = database.DialectSQLite
	database.IsInitialized = false
	nodeCache.Clear()

	t.Cleanup(func() {
		nodeCache.Clear()
		database.DB = oldDB
		database.Dialect = oldDialect
		database.IsInitialized = oldInitialized
		testutil.CloseDB(t, db)
	})
}

func createSyncTestNode(t *testing.T, name, link string) Node {
	t.Helper()
	node := Node{
		Name:     name,
		LinkName: name,
		Link:     link,
		LinkHash: hashNodeLink(link),
		Source:   "test",
		SourceID: 1,
		Protocol: "ss",
	}
	if err := database.DB.Create(&node).Error; err != nil {
		t.Fatalf("create node %s: %v", name, err)
	}
	nodeCache.Set(node.ID, node)
	return node
}

func TestApplyNodeSyncCommitsChangesAndRefreshesCache(t *testing.T) {
	setupNodeSyncTestDB(t)

	updated := createSyncTestNode(t, "old-name", "ss://old-link")
	deleted := createSyncTestNode(t, "to-delete", "ss://delete-link")
	if err := database.DB.Exec("INSERT INTO subcription_nodes (node_id) VALUES (?)", deleted.ID).Error; err != nil {
		t.Fatalf("insert association: %v", err)
	}

	added := Node{
		Name:        "added",
		LinkName:    "added",
		Link:        "ss://added-link",
		Source:      "test",
		SourceID:    1,
		SourceSort:  3,
		Protocol:    "ss",
		ContentHash: "added-content-hash",
	}
	err := ApplyNodeSync(context.Background(), NodeSyncChanges{
		Add: []Node{added},
		Update: []NodeInfoUpdate{{
			ID:         updated.ID,
			Name:       "new-name",
			LinkName:   "new-name",
			Link:       "ss://updated-link",
			ClashExtra: "smux:\n    enabled: true\n",
			SourceSort: 7,
		}},
		Delete: []int{deleted.ID},
	})
	if err != nil {
		t.Fatalf("ApplyNodeSync failed: %v", err)
	}

	var storedAdded Node
	if err := database.DB.Where("link_hash = ?", hashNodeLink("ss://added-link")).First(&storedAdded).Error; err != nil {
		t.Fatalf("load added node: %v", err)
	}
	if cached, ok := nodeCache.Get(storedAdded.ID); !ok || cached.Name != "added" {
		t.Fatalf("added node not refreshed in cache: %#v, ok=%v", cached, ok)
	}

	var storedUpdated Node
	if err := database.DB.First(&storedUpdated, updated.ID).Error; err != nil {
		t.Fatalf("load updated node: %v", err)
	}
	if storedUpdated.Name != "new-name" || storedUpdated.Link != "ss://updated-link" ||
		storedUpdated.LinkHash != hashNodeLink("ss://updated-link") ||
		storedUpdated.ClashExtra != "smux:\n    enabled: true\n" || storedUpdated.SourceSort != 7 {
		t.Fatalf("unexpected updated row: %#v", storedUpdated)
	}
	if cached, ok := nodeCache.Get(updated.ID); !ok || cached.Name != "new-name" ||
		cached.LinkHash != hashNodeLink("ss://updated-link") || cached.ClashExtra == "" {
		t.Fatalf("updated node cache not refreshed: %#v, ok=%v", cached, ok)
	}

	var deletedCount int64
	if err := database.DB.Model(&Node{}).Where("id = ?", deleted.ID).Count(&deletedCount).Error; err != nil || deletedCount != 0 {
		t.Fatalf("deleted node still present: count=%d err=%v", deletedCount, err)
	}
	var associationCount int64
	if err := database.DB.Table("subcription_nodes").Where("node_id = ?", deleted.ID).Count(&associationCount).Error; err != nil || associationCount != 0 {
		t.Fatalf("deleted node association still present: count=%d err=%v", associationCount, err)
	}
	if _, ok := nodeCache.Get(deleted.ID); ok {
		t.Fatal("deleted node still present in cache")
	}
}

func TestApplyNodeSyncRollsBackWhenWriteFails(t *testing.T) {
	setupNodeSyncTestDB(t)

	existing := createSyncTestNode(t, "existing", "ss://existing-link")
	updating := createSyncTestNode(t, "updating", "ss://updating-link")
	victim := createSyncTestNode(t, "victim", "ss://victim-link")
	if err := database.DB.Exec("INSERT INTO subcription_nodes (node_id) VALUES (?)", victim.ID).Error; err != nil {
		t.Fatalf("insert association: %v", err)
	}

	added := Node{Name: "added", LinkName: "added", Link: "ss://rollback-added", Source: "test", SourceID: 1}
	err := ApplyNodeSync(context.Background(), NodeSyncChanges{
		Add: []Node{added},
		Update: []NodeInfoUpdate{{
			ID:         updating.ID,
			Name:       "conflict",
			LinkName:   "conflict",
			Link:       existing.Link, // 与未删除节点 link_hash 冲突
			ClashExtra: "",
			SourceSort: 9,
		}},
		Delete: []int{victim.ID},
	})
	if err == nil {
		t.Fatal("expected unique conflict error, got nil")
	}

	var addedCount int64
	if err := database.DB.Model(&Node{}).Where("link_hash = ?", hashNodeLink(added.Link)).Count(&addedCount).Error; err != nil || addedCount != 0 {
		t.Fatalf("added node should be rolled back: count=%d err=%v", addedCount, err)
	}
	if _, ok := nodeCache.Get(updating.ID); !ok {
		t.Fatal("existing cache entry vanished after rollback")
	}
	var storedUpdated Node
	if err := database.DB.First(&storedUpdated, updating.ID).Error; err != nil {
		t.Fatalf("load updating node: %v", err)
	}
	if storedUpdated.Name != updating.Name || storedUpdated.Link != updating.Link || storedUpdated.LinkHash != updating.LinkHash {
		t.Fatalf("updating node should remain unchanged: %#v", storedUpdated)
	}
	var storedExisting Node
	if err := database.DB.First(&storedExisting, existing.ID).Error; err != nil {
		t.Fatalf("existing node should remain: %v", err)
	}
	var storedVictim Node
	if err := database.DB.First(&storedVictim, victim.ID).Error; err != nil {
		t.Fatalf("deleted node should be restored after rollback: %v", err)
	}
	if _, ok := nodeCache.Get(victim.ID); !ok {
		t.Fatal("deleted node should remain in cache after rollback")
	}
	var associationCount int64
	if err := database.DB.Table("subcription_nodes").Where("node_id = ?", victim.ID).Count(&associationCount).Error; err != nil || associationCount != 1 {
		t.Fatalf("association should remain after rollback: count=%d err=%v", associationCount, err)
	}
}

func TestApplyNodeSyncReplacesNodeSharingLink(t *testing.T) {
	setupNodeSyncTestDB(t)

	oldNode := createSyncTestNode(t, "same-name", "ss://shared-link")
	if err := database.DB.Exec("INSERT INTO subcription_nodes (node_id) VALUES (?)", oldNode.ID).Error; err != nil {
		t.Fatalf("insert association: %v", err)
	}

	newNode := Node{
		Name:        "same-name",
		LinkName:    "same-name",
		Link:        oldNode.Link,
		ClashExtra:  "smux:\n    enabled: true\n",
		Source:      "test",
		SourceID:    1,
		SourceSort:  1,
		Protocol:    "ss",
		ContentHash: "new-content-hash",
	}
	err := ApplyNodeSync(context.Background(), NodeSyncChanges{
		Add:    []Node{newNode},
		Delete: []int{oldNode.ID},
	})
	if err != nil {
		t.Fatalf("ApplyNodeSync replace failed: %v", err)
	}

	var rows []Node
	if err := database.DB.Where("link_hash = ?", hashNodeLink(oldNode.Link)).Find(&rows).Error; err != nil {
		t.Fatalf("load replaced nodes: %v", err)
	}
	if len(rows) != 1 || rows[0].ID == oldNode.ID || rows[0].ContentHash != "new-content-hash" || rows[0].ClashExtra == "" {
		t.Fatalf("unexpected replaced rows: %#v", rows)
	}
	if _, ok := nodeCache.Get(oldNode.ID); ok {
		t.Fatal("old node still present in cache")
	}
	if cached, ok := nodeCache.Get(rows[0].ID); !ok || cached.ContentHash != "new-content-hash" {
		t.Fatalf("replacement node not refreshed in cache: %#v, ok=%v", cached, ok)
	}
	var associationCount int64
	if err := database.DB.Table("subcription_nodes").Where("node_id = ?", oldNode.ID).Count(&associationCount).Error; err != nil || associationCount != 0 {
		t.Fatalf("old association should be removed: count=%d err=%v", associationCount, err)
	}
}

func TestApplyNodeSyncSwapsLinksWithoutUniqueHashConflict(t *testing.T) {
	setupNodeSyncTestDB(t)

	nodeA := createSyncTestNode(t, "node-a", "ss://link-a")
	nodeB := createSyncTestNode(t, "node-b", "ss://link-b")

	err := ApplyNodeSync(context.Background(), NodeSyncChanges{
		Update: []NodeInfoUpdate{
			{ID: nodeA.ID, Name: "node-a-swapped", LinkName: "node-a-swapped", Link: "ss://link-b", SourceSort: 1},
			{ID: nodeB.ID, Name: "node-b-swapped", LinkName: "node-b-swapped", Link: "ss://link-a", SourceSort: 2},
		},
	})
	if err != nil {
		t.Fatalf("ApplyNodeSync swap links failed: %v", err)
	}

	cachedA, okA := nodeCache.Get(nodeA.ID)
	cachedB, okB := nodeCache.Get(nodeB.ID)
	if !okA || !okB || cachedA.Link != "ss://link-b" || cachedB.Link != "ss://link-a" {
		t.Fatalf("swapped cache mismatch: A=%#v B=%#v", cachedA, cachedB)
	}
	if cachedA.LinkHash != hashNodeLink("ss://link-b") || cachedB.LinkHash != hashNodeLink("ss://link-a") {
		t.Fatalf("swapped link_hash mismatch: A=%s B=%s", cachedA.LinkHash, cachedB.LinkHash)
	}
}
