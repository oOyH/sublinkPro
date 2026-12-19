package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"sublink/cache"
	"sublink/database"
	"sublink/internal/testutil"
	"sublink/models"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupTemplateAPITestDB(t *testing.T) {
	t.Helper()

	oldDB := database.DB
	oldDialect := database.Dialect
	oldInitialized := database.IsInitialized
	oldBaseTemplateDir := baseTemplateDir

	db, err := gorm.Open(sqlite.Open(testutil.UniqueMemoryDSN(t, "template_api_test")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.AutoMigrate(&models.Template{}); err != nil {
		t.Fatalf("auto migrate templates: %v", err)
	}

	database.DB = db
	database.Dialect = database.DialectSQLite
	database.IsInitialized = false
	if err := models.InitTemplateCache(); err != nil {
		t.Fatalf("init template cache: %v", err)
	}
	cache.InvalidateAllTemplateContent()

	t.Cleanup(func() {
		cache.InvalidateAllTemplateContent()
		baseTemplateDir = oldBaseTemplateDir
		database.DB = oldDB
		database.Dialect = oldDialect
		database.IsInitialized = oldInitialized
		if oldDB != nil {
			_ = models.InitTemplateCache()
		}
		testutil.CloseDB(t, db)
	})
}

func TestGetTempSInfersSurgeCategoryWithoutMetadata(t *testing.T) {
	setupTemplateAPITestDB(t)

	templateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(templateDir, "surge.conf"), []byte("[General]\n"), 0600); err != nil {
		t.Fatalf("write surge template: %v", err)
	}
	baseTemplateDir = templateDir

	recorder := performJSONRequest(t, GetTempS, http.MethodGet, nil)
	response := decodeAPIResponse(t, recorder)
	if response.Code != 200 {
		t.Fatalf("expected response code 200, got %d", response.Code)
	}

	var templates []Temp
	if err := json.Unmarshal(response.Data, &templates); err != nil {
		t.Fatalf("unmarshal template list: %v", err)
	}
	if len(templates) != 1 {
		t.Fatalf("expected 1 template, got %d", len(templates))
	}
	if templates[0].File != "surge.conf" {
		t.Fatalf("expected surge.conf, got %q", templates[0].File)
	}
	if templates[0].Category != "surge" {
		t.Fatalf("expected inferred category surge, got %q", templates[0].Category)
	}
}

func TestSaveTemplateJSONPreservesLineEndings(t *testing.T) {
	setupTemplateAPITestDB(t)
	baseTemplateDir = t.TempDir()

	for _, tc := range []struct {
		handler gin.HandlerFunc
		oldname string
		text    string
	}{
		{AddTemp, "", "# 一行注释\n# 下一行注释\nmode: rule\n"},
		{UpdateTemp, "test.yaml", "# 编辑后的注释\r\nmode: global\r\n"},
	} {
		body := gin.H{"filename": "test.yaml", "oldname": tc.oldname, "text": tc.text}
		recorder := performJSONRequest(t, tc.handler, http.MethodPost, body)
		if response := decodeAPIResponse(t, recorder); response.Code != 200 {
			t.Fatalf("save template: %s", recorder.Body.String())
		}
		got, err := os.ReadFile(filepath.Join(baseTemplateDir, "test.yaml"))
		if err != nil || string(got) != tc.text {
			t.Fatalf("saved template = %q, err = %v; want %q", got, err, tc.text)
		}
	}
}

func TestAddTempAcceptsMultipartForm(t *testing.T) {
	setupTemplateAPITestDB(t)
	baseTemplateDir = t.TempDir()
	text := "# legacy\r\nmode: rule\r\n"

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for key, value := range map[string]string{"filename": "legacy.yaml", "text": text, "useProxy": "true"} {
		if err := form.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", &body)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	AddTemp(c)
	if response := decodeAPIResponse(t, recorder); response.Code != 200 {
		t.Fatalf("save form template: %s", recorder.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(baseTemplateDir, "legacy.yaml"))
	if err != nil || string(got) != text {
		t.Fatalf("saved template = %q, err = %v; want %q", got, err, text)
	}
	var tmpl models.Template
	if err := tmpl.FindByName("legacy.yaml"); err != nil || !tmpl.UseProxy {
		t.Fatalf("useProxy = %v, err = %v", tmpl.UseProxy, err)
	}
}

func TestWriteTemplateRollsBackFileOnDBError(t *testing.T) {
	setupTemplateAPITestDB(t)
	baseTemplateDir = t.TempDir()

	if err := writeTemplateFileAndMeta("orig.yaml", "", "mode: rule\n", "clash", "", false, "", false); err != nil {
		t.Fatalf("seed template: %v", err)
	}
	if err := writeTemplateFileAndMeta("other.yaml", "", "mode: global\n", "clash", "", false, "", false); err != nil {
		t.Fatalf("seed second template: %v", err)
	}
	// 删除磁盘文件但保留数据库唯一记录 other.yaml，模拟改名时文件通过检查而数据库唯一约束失败
	if err := os.Remove(filepath.Join(baseTemplateDir, "other.yaml")); err != nil {
		t.Fatalf("remove other.yaml: %v", err)
	}

	err := writeTemplateFileAndMeta("other.yaml", "orig.yaml", "mode: direct\n", "clash", "", false, "", false)
	if err == nil {
		t.Fatal("expected DB unique conflict error, got nil")
	}

	gotOrig, readErr := os.ReadFile(filepath.Join(baseTemplateDir, "orig.yaml"))
	if readErr != nil || string(gotOrig) != "mode: rule\n" {
		t.Fatalf("orig.yaml was not restored after rollback: got=%q err=%v", gotOrig, readErr)
	}
	if _, statErr := os.Stat(filepath.Join(baseTemplateDir, "other.yaml")); !os.IsNotExist(statErr) {
		t.Fatalf("orphan other.yaml should be removed on rollback, statErr=%v", statErr)
	}
}

func TestShouldResetClashExtraIgnoresRenameOnly(t *testing.T) {
	oldLink := "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLmNvbTo0NDM=#OldName"
	renamedLink := "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLmNvbTo0NDM=#NewName"
	changedPortLink := "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLmNvbTo4NDQz#NewName"

	if shouldResetClashExtra(oldLink, renamedLink) {
		t.Fatal("rename-only link change should preserve ClashExtra")
	}
	if !shouldResetClashExtra(oldLink, changedPortLink) {
		t.Fatal("connection port change should reset ClashExtra")
	}
}
