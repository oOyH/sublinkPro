package backup

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sublink/config"
	"sublink/database"
	"sublink/utils"
	"time"

	"gorm.io/gorm"
)

const (
	DefaultBackupKeepCount = 10
	backupFilenamePrefix   = "sublink-backup-"
	backupFilenameExt      = ".zip"
)

// BackupFileInfo 描述一个本地备份压缩包
type BackupFileInfo struct {
	Filename  string    `json:"filename"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// DefaultBackupDir 返回默认的本地备份存储目录（<dbPath>/backups）
func DefaultBackupDir() string {
	return filepath.Join(config.GetDBPath(), "backups")
}

// ValidateBackupFilename 严格校验备份文件名，防止路径穿越
func ValidateBackupFilename(filename string) error {
	trimmed := strings.TrimSpace(filename)
	if trimmed == "" {
		return fmt.Errorf("备份文件名不能为空")
	}
	if trimmed != filepath.Base(trimmed) || strings.ContainsAny(trimmed, `/\`) || strings.Contains(trimmed, "..") {
		return fmt.Errorf("非法备份文件名")
	}
	if !strings.HasSuffix(strings.ToLower(trimmed), backupFilenameExt) {
		return fmt.Errorf("仅支持 .zip 备份文件")
	}
	return nil
}

func createSQLiteBackupSnapshot(db *gorm.DB) (string, func(), error) {
	if db == nil {
		return "", nil, fmt.Errorf("database not initialized")
	}
	tmpDir, err := os.MkdirTemp("", "sublink-sqlite-backup-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() {
		_ = os.RemoveAll(tmpDir)
	}
	snapshotPath := filepath.Join(tmpDir, "sublink.db")
	if err := db.Exec("VACUUM INTO ?", snapshotPath).Error; err != nil {
		cleanup()
		return "", nil, err
	}
	return snapshotPath, cleanup, nil
}

func isLiveSQLiteFile(name string) bool {
	lower := strings.ToLower(name)
	return lower == "sublink.db" ||
		lower == "sublink.db-wal" ||
		lower == "sublink.db-shm" ||
		lower == "sublink.db-journal"
}

func addFileToZip(zipWriter *zip.Writer, srcPath, zipEntryName string) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = filepath.ToSlash(zipEntryName)
	header.Method = zip.Deflate
	writer, err := zipWriter.CreateHeader(header)
	if err != nil {
		return err
	}
	file, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(writer, file)
	return err
}

// BuildBackupZip 将数据库（SQLite WAL 使用 VACUUM INTO 一致性快照）和模板目录打包写入 dst。
func BuildBackupZip(dst io.Writer) error {
	zipWriter := zip.NewWriter(dst)

	dbPath := config.GetDBPath()
	templatePath := "template"
	if cwd, err := os.Getwd(); err == nil {
		templatePath = filepath.Join(cwd, "template")
	}

	var sqliteSnapshotPath string
	if database.Dialect == database.DialectSQLite && database.DB != nil {
		snapshotPath, cleanup, snapErr := createSQLiteBackupSnapshot(database.DB)
		if snapErr != nil {
			utils.Warn("SQLite VACUUM INTO 快照失败，回退为目录文件备份: %v", snapErr)
		} else {
			sqliteSnapshotPath = snapshotPath
			defer cleanup()
		}
	}

	type backupFolder struct {
		sourcePath string
		zipName    string
	}
	folders := []backupFolder{
		{sourcePath: dbPath, zipName: "db"},
		{sourcePath: templatePath, zipName: "template"},
	}

	backupsDirClean := filepath.Clean(DefaultBackupDir())

	for _, folder := range folders {
		baseDir := folder.sourcePath
		zipPrefix := folder.zipName

		if _, statErr := os.Stat(baseDir); os.IsNotExist(statErr) {
			continue
		}

		walkErr := filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			// 避免把历史本地备份目录递归打进新备份包
			if info.IsDir() && filepath.Clean(path) == backupsDirClean {
				return filepath.SkipDir
			}
			// 跳过 GeoIP 数据库文件，该文件体积大且可重新下载
			if !info.IsDir() && info.Name() == "GeoLite2-City.mmdb" {
				return nil
			}
			// 已生成 SQLite 一致性快照时，跳过活数据库及 -wal/-shm/-journal 文件
			if zipPrefix == "db" && sqliteSnapshotPath != "" && !info.IsDir() && isLiveSQLiteFile(info.Name()) {
				return nil
			}

			relPath, err := filepath.Rel(baseDir, path)
			if err != nil {
				return err
			}
			header, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			if relPath == "." {
				header.Name = zipPrefix
			} else {
				header.Name = filepath.ToSlash(filepath.Join(zipPrefix, relPath))
			}
			if info.IsDir() {
				header.Name += "/"
			} else {
				header.Method = zip.Deflate
			}

			writer, err := zipWriter.CreateHeader(header)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				file, err := os.Open(path)
				if err != nil {
					return err
				}
				_, copyErr := io.Copy(writer, file)
				_ = file.Close()
				if copyErr != nil {
					return copyErr
				}
			}
			return nil
		})
		if walkErr != nil {
			_ = zipWriter.Close()
			return fmt.Errorf("备份目录 '%s' 失败: %w", zipPrefix, walkErr)
		}
	}

	if sqliteSnapshotPath != "" {
		if err := addFileToZip(zipWriter, sqliteSnapshotPath, "db/sublink.db"); err != nil {
			_ = zipWriter.Close()
			return fmt.Errorf("写入 SQLite 快照失败: %w", err)
		}
	}

	if err := zipWriter.Close(); err != nil {
		return fmt.Errorf("关闭压缩包失败: %w", err)
	}
	return nil
}

// CreateLocalBackup 在指定目录生成一份带时间戳的备份 zip，并按 keepCount 自动轮转清理旧备份。
func CreateLocalBackup(dir string, keepCount int) (BackupFileInfo, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultBackupDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return BackupFileInfo{}, fmt.Errorf("创建备份目录失败: %w", err)
	}

	filename := fmt.Sprintf("%s%s%s", backupFilenamePrefix, time.Now().Format("20060102-150405.000"), backupFilenameExt)
	finalPath := filepath.Join(dir, filename)
	tmpPath := finalPath + ".tmp"

	f, err := os.Create(tmpPath)
	if err != nil {
		return BackupFileInfo{}, fmt.Errorf("创建临时备份文件失败: %w", err)
	}
	buildErr := BuildBackupZip(f)
	syncErr := f.Sync()
	closeErr := f.Close()
	if buildErr != nil {
		_ = os.Remove(tmpPath)
		return BackupFileInfo{}, buildErr
	}
	if syncErr != nil {
		_ = os.Remove(tmpPath)
		return BackupFileInfo{}, syncErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return BackupFileInfo{}, closeErr
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return BackupFileInfo{}, fmt.Errorf("写入备份文件失败: %w", err)
	}

	info, err := os.Stat(finalPath)
	if err != nil {
		return BackupFileInfo{}, err
	}

	if keepCount > 0 {
		_ = PruneLocalBackups(dir, keepCount)
	}

	return BackupFileInfo{
		Filename:  filename,
		Size:      info.Size(),
		CreatedAt: info.ModTime(),
	}, nil
}

// ListLocalBackups 列出目录下的本地备份文件（按创建时间倒序）。
func ListLocalBackups(dir string) ([]BackupFileInfo, error) {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultBackupDir()
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []BackupFileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}

	list := make([]BackupFileInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(entry.Name()), backupFilenameExt) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		list = append(list, BackupFileInfo{
			Filename:  entry.Name(),
			Size:      info.Size(),
			CreatedAt: info.ModTime(),
		})
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].Filename > list[j].Filename
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

// PruneLocalBackups 仅保留最新的 keepCount 份备份文件，删除更早的备份。
func PruneLocalBackups(dir string, keepCount int) error {
	if keepCount <= 0 {
		return nil
	}
	list, err := ListLocalBackups(dir)
	if err != nil || len(list) <= keepCount {
		return err
	}
	for _, item := range list[keepCount:] {
		_ = os.Remove(filepath.Join(dir, item.Filename))
	}
	return nil
}
