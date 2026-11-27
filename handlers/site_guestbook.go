package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"agentic-ai-backend/config"
	"agentic-ai-backend/internal/sitebuilder"
	"agentic-ai-backend/models"
)

// A guest book shows a wish on the website only after the owner chose to show it
// (WEBSITE-BUILDER.md, section 4, "Guest book"). Which wishes are shown is kept in
// one small file in the website's data folder, guestbook.json: {"shown": [ids]}.
//
// The API server is the only one that writes it, by writing a new file and renaming
// it over the old one; the website's fixed server/routes/forms.js only reads it. The
// API server never opens the website's SQLite file for writing (the website writes it
// at the same time, through a Docker mount) and never runs the website's code.
const (
	guestbookFile      = "guestbook.json"
	guestbookFileLimit = 1 << 20
	// guestbookMarker is how a version's forms.js shows it reads guestbook.json.
	guestbookMarker = "guestbook.json"
)

type guestbookState struct {
	Shown []int64 `json:"shown"`
}

var guestbookLocks sync.Map // path -> *sync.Mutex

func guestbookLock(path string) *sync.Mutex {
	lock, _ := guestbookLocks.LoadOrStore(path, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func guestbookPath(siteID uint, kind string) string {
	return filepath.Join(sitebuilder.LoadSettings().DataDir(siteID, kind), guestbookFile)
}

// readShown returns the shown wishes of a data folder, and whether the file exists.
func readShown(path string) (map[int64]bool, bool, error) {
	shown := map[int64]bool{}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return shown, false, nil
	}
	if err != nil {
		return shown, false, err
	}
	if info.Size() > guestbookFileLimit {
		return shown, true, fmt.Errorf("%s is too large", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return shown, true, err
	}
	var state guestbookState
	if err := json.Unmarshal(raw, &state); err != nil {
		return shown, true, err
	}
	for _, id := range state.Shown {
		if id > 0 {
			shown[id] = true
		}
	}
	return shown, true, nil
}

// writeShown replaces the file in one step, so the website never reads half of it.
func writeShown(path string, shown map[int64]bool) error {
	ids := make([]int64, 0, len(shown))
	for id, on := range shown {
		if on {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	raw, _ := json.Marshal(guestbookState{Shown: ids})
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp := path + ".new"
	if err := os.WriteFile(temp, raw, 0o644); err != nil {
		return err
	}
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		// On Windows a rename fails while the website happens to be reading the file.
		if err = os.Rename(temp, path); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = os.Remove(temp)
	return err
}

// guestbookForms are the names of the brief's forms marked as a guest book.
func guestbookForms(site *models.Site) map[string]bool {
	forms := map[string]bool{}
	if site.BriefJSON == "" {
		return forms
	}
	var brief sitebuilder.Brief
	if json.Unmarshal([]byte(site.BriefJSON), &brief) != nil {
		return forms
	}
	for _, form := range brief.Forms {
		if form.Guestbook {
			forms[form.Name] = true
		}
	}
	return forms
}

// messagesKind is the data folder the owner manages: the live website once published,
// before that the preview, whose messages are tests.
func messagesKind(site *models.Site) (kind string, test bool) {
	if site.PublishedReleaseID == nil {
		return "preview", true
	}
	return "live", false
}

// SetSiteMessageShown answers PUT /api/sites/:id/messages/:messageId/shown with
// {"shown": true|false}: the owner shows a wish on the website's guest book, or hides
// it again. Only messages of a guest book form can be shown.
func SetSiteMessageShown(c *gin.Context) {
	site, _, ok := loadOwnedSite(c)
	if !ok {
		return
	}
	messageID, err := strconv.ParseInt(c.Param("messageId"), 10, 64)
	if err != nil || messageID <= 0 {
		siteError(c, http.StatusNotFound, "not_found", "Pesan tidak ditemukan.")
		return
	}
	var req struct {
		Shown *bool `json:"shown"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Shown == nil {
		siteError(c, http.StatusBadRequest, "invalid", "Format permintaan tidak valid.")
		return
	}
	kind, _ := messagesKind(site)
	form, err := siteMessageForm(siteDatabasePath(site.ID, kind), messageID)
	if err != nil {
		log.Printf("[MESSAGES] site %d: %v", site.ID, err)
		siteError(c, http.StatusInternalServerError, "messages", "Pesan belum bisa dibaca.")
		return
	}
	if form == "" {
		siteError(c, http.StatusNotFound, "not_found", "Pesan tidak ditemukan.")
		return
	}
	if !guestbookForms(site)[form] {
		siteError(c, http.StatusConflict, "not_guestbook", "Pesan ini tidak bisa tampil di website.")
		return
	}
	path := guestbookPath(site.ID, kind)
	lock := guestbookLock(path)
	lock.Lock()
	defer lock.Unlock()
	shown, _, err := readShown(path)
	if err != nil {
		log.Printf("[MESSAGES] site %d: %s unreadable, starting again: %v", site.ID, path, err)
	}
	shown[messageID] = *req.Shown
	if err := writeShown(path, shown); err != nil {
		log.Printf("[MESSAGES] site %d: %v", site.ID, err)
		siteError(c, http.StatusInternalServerError, "messages", "Pesan belum bisa diubah.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "shown": *req.Shown})
}

// siteMessageForm is the form a message was sent through, or "" when there is none.
func siteMessageForm(path string, messageID int64) (string, error) {
	db, err := openSiteDatabase(path)
	if err != nil || db == nil {
		return "", err
	}
	defer db.Close()
	var form string
	err = db.QueryRow("SELECT form FROM submissions WHERE id = ?", messageID).Scan(&form)
	if err != nil && strings.Contains(err.Error(), "no rows") {
		return "", nil
	}
	return form, err
}

// keepGuestbookShownOnPublish runs before a release is made. Websites made before
// wishes needed the owner's choice showed every wish at once; when such a website is
// published with the new guest book for the first time, the wishes its visitors could
// already read stay on it. Every other website starts with none shown.
func keepGuestbookShownOnPublish(site *models.Site) {
	path := guestbookPath(site.ID, "live")
	lock := guestbookLock(path)
	lock.Lock()
	defer lock.Unlock()
	if _, exists, _ := readShown(path); exists {
		return
	}
	shown := map[int64]bool{}
	var last models.SiteRelease
	if config.DB.Where("site_id = ?", site.ID).Order("number DESC").First(&last).Error == nil {
		var version models.SiteVersion
		if config.DB.First(&version, last.SiteVersionID).Error == nil {
			forms := filepath.Join(sitebuilder.LoadSettings().VersionDir(site.ID, version.Number), "source", "server", "routes", "forms.js")
			if raw, err := os.ReadFile(forms); err == nil && !strings.Contains(string(raw), guestbookMarker) {
				guestbooks := guestbookForms(site)
				messages, err := readSiteMessagesForms(siteDatabasePath(site.ID, "live"))
				if err != nil {
					log.Printf("[MESSAGES] site %d: %v", site.ID, err)
				}
				for id, form := range messages {
					if guestbooks[form] {
						shown[id] = true
					}
				}
			}
		}
	}
	if len(shown) == 0 {
		return // no file means no wish is shown
	}
	if err := writeShown(path, shown); err != nil {
		log.Printf("[MESSAGES] site %d: %v", site.ID, err)
	}
}

// readSiteMessagesForms maps every message id of a SQLite file to its form.
func readSiteMessagesForms(path string) (map[int64]string, error) {
	forms := map[int64]string{}
	db, err := openSiteDatabase(path)
	if err != nil || db == nil {
		return forms, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT id, form FROM submissions")
	if err != nil {
		return forms, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var form string
		if err := rows.Scan(&id, &form); err != nil {
			return forms, err
		}
		forms[id] = form
	}
	return forms, rows.Err()
}
