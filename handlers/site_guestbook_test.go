package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"agentic-ai-backend/config"
	"agentic-ai-backend/internal/sitebuilder"
	"agentic-ai-backend/models"
)

func TestShownWishesFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live", guestbookFile)
	if shown, exists, err := readShown(path); err != nil || exists || len(shown) != 0 {
		t.Fatalf("no file = %v %v %v", shown, exists, err)
	}
	if err := writeShown(path, map[int64]bool{3: true, 1: true, 2: false}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != `{"shown":[1,3]}` {
		t.Errorf("file = %s", raw)
	}
	shown, exists, err := readShown(path)
	if err != nil || !exists || !shown[1] || !shown[3] || shown[2] {
		t.Errorf("read back = %v %v %v", shown, exists, err)
	}
}

// guestbookTestDB opens the test database, or skips without SKILLS_TEST_DATABASE_URL.
func guestbookTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("SKILLS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SKILLS_TEST_DATABASE_URL is not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	})
	config.DB = db
	if err := migrateAll(db); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SITE_DATA_ROOT", t.TempDir())
	return db
}

// The owner shows a wish of a guest book and hides it again; a message of another
// form cannot be shown; another person can do neither.
func TestOwnerShowsAndHidesWishes(t *testing.T) {
	db := guestbookTestDB(t)
	suffix := strconv.Itoa(os.Getpid())
	owner := models.User{Name: "Owner", Email: "wishes-owner-" + suffix + "@example.test"}
	stranger := models.User{Name: "Stranger", Email: "wishes-stranger-" + suffix + "@example.test"}
	for _, u := range []*models.User{&owner, &stranger} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	brief := `{"name":"Dimas dan Ayu","forms":[{"name":"ucapan","guestbook":true},{"name":"kontak"}]}`
	site := models.Site{UserID: owner.ID, Name: "Dimas dan Ayu", Status: models.SiteStatusReady, BriefJSON: brief}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Unscoped().Delete(&site)
		db.Unscoped().Delete(&owner)
		db.Unscoped().Delete(&stranger)
	})
	writeSiteDatabase(t, siteDatabasePath(site.ID, "preview"),
		[2]string{"ucapan", `{"name":"Rina","message":"Selamat!","attend":"hadir","phone":"0812"}`},
		[2]string{"kontak", `{"name":"Budi","message":"Halo"}`})

	router := func(as uint) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Set("user_id", as); c.Next() })
		r.GET("/sites/:id/messages", GetSiteMessages)
		r.PUT("/sites/:id/messages/:messageId/shown", SetSiteMessageShown)
		return r
	}
	base := "/sites/" + strconv.Itoa(int(site.ID)) + "/messages"
	put := func(as uint, messageID string, shown bool) int {
		res := httptest.NewRecorder()
		body := strings.NewReader(`{"shown":` + strconv.FormatBool(shown) + `}`)
		router(as).ServeHTTP(res, httptest.NewRequest("PUT", base+"/"+messageID+"/shown", body))
		return res.Code
	}
	messages := func() map[string]siteMessage {
		res := httptest.NewRecorder()
		router(owner.ID).ServeHTTP(res, httptest.NewRequest("GET", base, nil))
		var body struct {
			Messages []siteMessage `json:"messages"`
		}
		_ = json.Unmarshal(res.Body.Bytes(), &body)
		out := map[string]siteMessage{}
		for _, m := range body.Messages {
			out[m.Form] = m
		}
		return out
	}

	got := messages()
	if !got["ucapan"].Guestbook || got["kontak"].Guestbook || got["ucapan"].Shown {
		t.Fatalf("before the owner chose = %+v", got)
	}
	if code := put(stranger.ID, "1", true); code != http.StatusNotFound {
		t.Errorf("another person showing a wish = %d, want 404", code)
	}
	if code := put(owner.ID, "2", true); code != http.StatusConflict {
		t.Errorf("showing a message of a form that is not a guest book = %d, want 409", code)
	}
	if code := put(owner.ID, "99", true); code != http.StatusNotFound {
		t.Errorf("showing a message that does not exist = %d, want 404", code)
	}
	if code := put(owner.ID, "1", true); code != http.StatusOK {
		t.Fatalf("owner showing a wish = %d", code)
	}
	if !messages()["ucapan"].Shown {
		t.Error("the wish is not shown after showing it")
	}
	if raw, _ := os.ReadFile(guestbookPath(site.ID, "preview")); string(raw) != `{"shown":[1]}` {
		t.Errorf("guestbook.json = %s", raw)
	}
	if code := put(owner.ID, "1", false); code != http.StatusOK {
		t.Fatalf("owner hiding a wish = %d", code)
	}
	if messages()["ucapan"].Shown {
		t.Error("the wish is still shown after hiding it")
	}
	// The preview's choices never touch the live website's data.
	if _, err := os.Stat(guestbookPath(site.ID, "live")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("live guestbook.json exists: %v", err)
	}
}

// A website whose live version still showed every wish keeps them shown when it is
// published with the new guest book; a website already on it starts with none.
func TestPublishKeepsWishesAnOldWebsiteShowed(t *testing.T) {
	db := guestbookTestDB(t)
	owner := models.User{Name: "Owner", Email: "wishes-publish-" + strconv.Itoa(os.Getpid()) + "@example.test"}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatal(err)
	}
	site := models.Site{UserID: owner.ID, Name: "Old", Status: models.SiteStatusReady, BriefJSON: `{"forms":[{"name":"ucapan","guestbook":true},{"name":"rsvp"}]}`}
	if err := db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	version := models.SiteVersion{SiteID: site.ID, Number: 1}
	if err := db.Create(&version).Error; err != nil {
		t.Fatal(err)
	}
	release := models.SiteRelease{SiteID: site.ID, SiteVersionID: version.ID, Number: 1, Status: models.ReleaseLive, PublishedAt: time.Now()}
	if err := db.Create(&release).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Unscoped().Where("site_id = ?", site.ID).Delete(&models.SiteRelease{})
		db.Unscoped().Where("site_id = ?", site.ID).Delete(&models.SiteVersion{})
		db.Unscoped().Delete(&site)
		db.Unscoped().Delete(&owner)
	})
	forms := filepath.Join(sitebuilder.LoadSettings().VersionDir(site.ID, 1), "source", "server", "routes", "forms.js")
	if err := os.MkdirAll(filepath.Dir(forms), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(forms, []byte("// lists every wish"), 0o644)
	writeSiteDatabase(t, siteDatabasePath(site.ID, "live"),
		[2]string{"ucapan", `{"name":"Rina","message":"Selamat!"}`},
		[2]string{"rsvp", `{"name":"Budi"}`})

	keepGuestbookShownOnPublish(&site)
	if raw, _ := os.ReadFile(guestbookPath(site.ID, "live")); string(raw) != `{"shown":[1]}` {
		t.Fatalf("after publishing an old website: guestbook.json = %s, want the one wish", raw)
	}
	// The file exists now: a later publish leaves the owner's choices alone.
	writeSiteDatabase(t, siteDatabasePath(site.ID, "live"), [2]string{"ucapan", `{"name":"Sari","message":"Bahagia"}`})
	keepGuestbookShownOnPublish(&site)
	if raw, _ := os.ReadFile(guestbookPath(site.ID, "live")); string(raw) != `{"shown":[1]}` {
		t.Errorf("a later publish changed guestbook.json to %s", raw)
	}
	// A website already on the new guest book starts with none shown.
	_ = os.Remove(guestbookPath(site.ID, "live"))
	_ = os.WriteFile(forms, []byte("readFileSync(join(dir, 'guestbook.json'))"), 0o644)
	keepGuestbookShownOnPublish(&site)
	if _, err := os.Stat(guestbookPath(site.ID, "live")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a website on the new guest book got wishes shown: %v", err)
	}
}
