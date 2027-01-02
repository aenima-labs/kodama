package api

import (
	"bufio"
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
)

// donorView decides which memorome files a donor may see. What a listener
// said is between them and Kodama: the transcripts of listener sessions and
// Kodama's notes from them stay hidden. Operators read them on the platform.
type donorView struct {
	root string // the presence's memorome folder
	// roles is the role of each of the presence's sessions, by session id.
	roles map[string]string
}

func newDonorView(ctx context.Context, db *data.DB, root, presenceID string) (donorView, error) {
	rows, err := db.Query(ctx, `SELECT id, COALESCE(role, '') FROM sessions WHERE presence_id = ?`, presenceID)
	if err != nil {
		return donorView{}, err
	}
	defer rows.Close()
	v := donorView{root: root, roles: map[string]string{}}
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return donorView{}, err
		}
		v.roles[strings.ToLower(id)] = role
	}
	return v, rows.Err()
}

// shows reports whether the donor may see the file at rel, a slash path under
// the presence's folder. Case is ignored, because the disk may ignore it.
func (v donorView) shows(rel string) bool {
	clean := strings.ToLower(path.Clean(filepath.ToSlash(rel)))
	for _, dir := range []string{"compiled/kodama", "compiled/listeners"} {
		if clean == dir || strings.HasPrefix(clean, dir+"/") {
			return false
		}
	}
	if !strings.HasPrefix(clean, "raw/transcripts/") {
		return true
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path.Base(clean), "session-"), ".md")
	switch v.roles[id] {
	case "donor":
		return true
	case "listener":
		return false
	}
	// The database no longer knows the session, or never did: an interview
	// added by hand has no mode line, and every stored session's file has one.
	mode, err := transcriptMode(filepath.Join(v.root, filepath.FromSlash(path.Clean(filepath.ToSlash(rel)))))
	return err == nil && (mode == "" || mode == transcriptModeDonation)
}

// transcriptMode reads the mode line of a transcript's front matter. It is
// empty when the file has none.
func transcriptMode(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	if !lines.Scan() || strings.TrimSpace(lines.Text()) != "---" {
		return "", lines.Err()
	}
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "---" {
			break
		}
		if mode, ok := strings.CutPrefix(line, "mode:"); ok {
			return strings.TrimSpace(mode), nil
		}
	}
	return "", lines.Err()
}
