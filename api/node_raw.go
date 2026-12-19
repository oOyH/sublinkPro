package api

import (
	"encoding/json"
	"strconv"
	"sublink/database"
	"sublink/models"
	"sublink/node/protocol"
	"sublink/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// GetProtocolUIMeta 获取协议 UI 元数据（包含颜色、图标等）
// GET /api/v1/nodes/protocol-ui-meta
func GetProtocolUIMeta(c *gin.Context) {
	metas := protocol.GetAllProtocolMeta()
	utils.OkWithData(c, metas)
}

// ParseNodeLinkAPI 解析节点链接
// GET /api/v1/nodes/parse-link?link=xxx
func ParseNodeLinkAPI(c *gin.Context) {
	link := c.Query("link")
	if link == "" {
		utils.FailWithMsg(c, "链接不能为空")
		return
	}

	info, err := protocol.ParseNodeLink(link)
	if err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}

	utils.OkWithData(c, info)
}

// UpdateNodeRawRequest 更新节点原始信息请求
type UpdateNodeRawRequest struct {
	NodeID int                    `json:"nodeId"` // 节点 ID
	Fields map[string]interface{} `json:"fields"` // 要更新的字段
}

// UpdateNodeRawInfo 更新节点原始信息
// POST /api/v1/nodes/update-raw
func UpdateNodeRawInfo(c *gin.Context) {
	var req UpdateNodeRawRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.FailWithMsg(c, "请求参数错误")
		return
	}

	if req.NodeID <= 0 {
		utils.FailWithMsg(c, "节点ID无效")
		return
	}

	// 获取节点
	var node models.Node
	node.ID = req.NodeID
	if err := node.GetByID(); err != nil {
		utils.FailWithMsg(c, "节点不存在")
		return
	}

	// 将字段转为 JSON
	fieldsJSON, err := json.Marshal(req.Fields)
	if err != nil {
		utils.FailWithMsg(c, "字段序列化失败")
		return
	}

	// 更新链接
	newLink, err := protocol.UpdateNodeLinkFields(node.Link, string(fieldsJSON))
	if err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}

	// 检查新 Link 是否与其他节点冲突
	var existingNode models.Node
	err = database.DB.Where("link = ? AND id != ?", newLink, req.NodeID).First(&existingNode).Error
	if err == nil {
		utils.FailWithMsg(c, "已存在相同连接的节点: "+existingNode.Name)
		return
	} else if err != gorm.ErrRecordNotFound {
		utils.FailWithMsg(c, "检查节点冲突失败")
		return
	}

	// 解析新链接以获取可能更新的名称
	newInfo, err := protocol.ParseNodeLink(newLink)
	if err != nil {
		utils.FailWithMsg(c, "解析新链接失败")
		return
	}

	// 获取节点名称（不同协议名称字段不同）
	newLinkName := protocol.ExtractNodeNameFromFields(newInfo.Protocol, newInfo.Fields)

	originalLink := node.Link
	if shouldResetClashExtra(originalLink, newLink) {
		// 仅当实际连接参数发生变化时丢弃旧的未建模 Clash 属性，避免仅改名称时误清空。
		node.ClashExtra = ""
	}
	node.Link = newLink
	if newLinkName != "" {
		if node.LinkName == node.Name {
			node.Name = newLinkName
		}
		node.LinkName = newLinkName
	}
	if identity, identityErr := protocol.ExtractLinkIdentity(newLink); identityErr == nil {
		node.LinkAddress = identity.Address
		node.LinkHost = identity.Host
		node.LinkPort = identity.Port
	}
	node.Protocol = protocol.GetProtocolFromLink(newLink)
	proxy, proxyErr := protocol.LinkToProxy(protocol.Urls{Url: newLink, ClashExtra: node.ClashExtra}, protocol.OutputConfig{})
	if proxyErr != nil {
		utils.FailWithMsg(c, "生成节点配置失败: "+proxyErr.Error())
		return
	}
	node.ContentHash = protocol.GenerateProxyContentHash(proxy)

	if err := node.Update(); err != nil {
		utils.FailWithMsg(c, "更新数据库失败")
		return
	}

	utils.OkWithData(c, gin.H{
		"link":     node.Link,
		"linkName": newLinkName,
	})
}

// shouldResetClashExtra 判断新旧链接的实际连接配置是否发生变化。
// 忽略节点名称（fragment / ps / remarks）与编码表示差异，避免仅重命名节点就误清空保留的 ClashExtra。
func shouldResetClashExtra(oldLink, newLink string) bool {
	if oldLink == newLink {
		return false
	}
	oldProxy, oldErr := protocol.LinkToProxy(protocol.Urls{Url: oldLink}, protocol.OutputConfig{})
	newProxy, newErr := protocol.LinkToProxy(protocol.Urls{Url: newLink}, protocol.OutputConfig{})
	if oldErr != nil || newErr != nil {
		return true
	}
	oldHash := protocol.GenerateProxyContentHash(oldProxy)
	newHash := protocol.GenerateProxyContentHash(newProxy)
	if oldHash == "" || newHash == "" {
		return true
	}
	return oldHash != newHash
}

// GetNodeRawInfo 获取节点原始信息
// GET /api/v1/nodes/raw-info?id=xxx
func GetNodeRawInfo(c *gin.Context) {
	idStr := c.Query("id")
	if idStr == "" {
		utils.FailWithMsg(c, "节点ID不能为空")
		return
	}

	nodeID, err := strconv.Atoi(idStr)
	if err != nil {
		utils.FailWithMsg(c, "节点ID格式错误")
		return
	}

	// 获取节点
	var node models.Node
	node.ID = nodeID
	if err := node.GetByID(); err != nil {
		utils.FailWithMsg(c, "节点不存在")
		return
	}

	// 解析链接
	info, err := protocol.ParseNodeLink(node.Link)
	if err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}

	utils.OkWithData(c, info)
}
