package models

import (
	"context"
	"errors"
	"fmt"
	"sublink/database"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NodeSyncChanges 描述一次订阅刷新需要提交的节点变更。
type NodeSyncChanges struct {
	Add    []Node
	Update []NodeInfoUpdate
	Delete []int
}

// ApplyNodeSync 在单个事务中提交新增、更新和删除节点，并在提交成功后刷新节点缓存。
// 任一步骤失败都会整体回滚，避免订阅刷新留下部分写入却继续清理旧节点的状态。
func ApplyNodeSync(ctx context.Context, changes NodeSyncChanges) error {
	if len(changes.Add) == 0 && len(changes.Update) == 0 && len(changes.Delete) == 0 {
		return nil
	}
	if database.DB == nil {
		return errors.New("数据库未初始化")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	adds := append([]Node(nil), changes.Add...)
	addedHashes := make([]string, 0, len(adds))
	for i := range adds {
		adds[i].syncLinkHash()
		addedHashes = append(addedHashes, adds[i].LinkHash)
	}

	updateIDs := make([]int, 0, len(changes.Update))
	for _, update := range changes.Update {
		updateIDs = append(updateIDs, update.ID)
	}

	var persistedAdds []Node
	var persistedUpdates []Node
	now := time.Now()

	err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先删除旧节点，释放可能被新节点或更新项复用的 link_hash 唯一约束。
		hasSubNodesTable := len(changes.Delete) > 0 && tx.Migrator().HasTable("subcription_nodes")
		for _, ids := range database.ChunkIntSlice(changes.Delete, database.BatchSize) {
			if len(ids) == 0 {
				continue
			}
			if hasSubNodesTable {
				if err := tx.Exec("DELETE FROM subcription_nodes WHERE node_id IN ?", ids).Error; err != nil {
					return fmt.Errorf("解除订阅节点关联失败: %w", err)
				}
			}
			if err := tx.Where("id IN ?", ids).Delete(&Node{}).Error; err != nil {
				return fmt.Errorf("删除失效订阅节点失败: %w", err)
			}
		}

		// 若同一批次中多个更新项之间发生 link_hash 互换，直接逐条更新会撞唯一索引。
		// 在事务内先为本批次待更新节点分配临时占位 link_hash，再写回最终值，彻底避免互换冲突。
		if len(changes.Update) > 1 {
			for idx, update := range changes.Update {
				tempHash := fmt.Sprintf("__sync_swap_%d_%d", update.ID, idx)
				if err := tx.Model(&Node{}).Where("id = ?", update.ID).Update("link_hash", tempHash).Error; err != nil {
					return fmt.Errorf("预处理订阅节点链接哈希失败 ID=%d: %w", update.ID, err)
				}
			}
		}

		for _, update := range changes.Update {
			fields := map[string]interface{}{
				"name":        update.Name,
				"link_name":   update.LinkName,
				"link":        update.Link,
				"link_hash":   hashNodeLink(update.Link),
				"clash_extra": update.ClashExtra,
				"source_sort": update.SourceSort,
				"updated_at":  now,
			}
			if update.ContentHash != "" {
				fields["content_hash"] = update.ContentHash
			}
			if err := tx.Model(&Node{}).Where("id = ?", update.ID).Updates(fields).Error; err != nil {
				return fmt.Errorf("更新订阅节点信息失败 ID=%d: %w", update.ID, err)
			}
		}

		if len(updateIDs) > 0 {
			for _, ids := range database.ChunkIntSlice(updateIDs, database.BatchSize) {
				var rows []Node
				if err := tx.Where("id IN ?", ids).Find(&rows).Error; err != nil {
					return fmt.Errorf("读取更新后的订阅节点失败: %w", err)
				}
				persistedUpdates = append(persistedUpdates, rows...)
			}
		}

		for _, chunk := range chunkNodes(adds, database.BatchSize) {
			result := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "link_hash"}},
				DoNothing: true,
			}).Create(&chunk)
			if result.Error != nil {
				return fmt.Errorf("写入订阅节点失败: %w", result.Error)
			}
		}

		if len(addedHashes) > 0 {
			for _, hashes := range chunkStrings(addedHashes, database.BatchSize) {
				var rows []Node
				if err := tx.Where("link_hash IN ?", hashes).Find(&rows).Error; err != nil {
					return fmt.Errorf("读取新增订阅节点失败: %w", err)
				}
				persistedAdds = append(persistedAdds, rows...)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	for _, node := range persistedAdds {
		nodeCache.Set(node.ID, node)
	}
	for _, node := range persistedUpdates {
		nodeCache.Set(node.ID, node)
	}
	for _, id := range changes.Delete {
		nodeCache.Delete(id)
	}
	return nil
}

func chunkStrings(values []string, chunkSize int) [][]string {
	if chunkSize <= 0 {
		chunkSize = database.BatchSize
	}
	if len(values) == 0 {
		return nil
	}
	chunks := make([][]string, 0, (len(values)+chunkSize-1)/chunkSize)
	for start := 0; start < len(values); start += chunkSize {
		end := start + chunkSize
		if end > len(values) {
			end = len(values)
		}
		chunks = append(chunks, values[start:end])
	}
	return chunks
}
