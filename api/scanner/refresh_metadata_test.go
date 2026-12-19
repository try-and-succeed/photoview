package scanner_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/photoview/photoview/api/graphql/models"
	"github.com/photoview/photoview/api/scanner"
	"github.com/photoview/photoview/api/test_utils"
)

func copyTestFile(t *testing.T, src, dst string) {
	t.Helper()

	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// staleMedia stores a media as an earlier scan left it: an EXIF row and a
// date shot that no longer match the file.
func staleMedia(t *testing.T, db *gorm.DB, albumID int, path string) models.Media {
	t.Helper()

	staleDate := time.Date(2026, 12, 18, 13, 26, 37, 0, time.UTC)
	staleCamera := "stale camera"
	exifRow := models.MediaEXIF{Camera: &staleCamera, DateShot: &staleDate}
	if err := db.Create(&exifRow).Error; err != nil {
		t.Fatal(err)
	}

	media := models.Media{
		Title:    filepath.Base(path),
		Path:     path,
		AlbumID:  albumID,
		Type:     models.MediaTypePhoto,
		DateShot: staleDate,
		ExifID:   &exifRow.ID,
	}
	if err := db.Create(&media).Error; err != nil {
		t.Fatal(err)
	}

	return media
}

func reloadMedia(t *testing.T, db *gorm.DB, id int) models.Media {
	t.Helper()

	var media models.Media
	if err := db.Preload("Exif").First(&media, id).Error; err != nil {
		t.Fatal(err)
	}

	return media
}

func TestRefreshAlbumMetadata(t *testing.T) {
	test_utils.FilesystemTest(t)
	db := test_utils.DatabaseTest(t)

	dir := t.TempDir()
	testData := "./externaltools/exif/test_data"

	// bird.jpg carries its own date, stripped.jpg none, so the file date counts.
	withExif := filepath.Join(dir, "bird.jpg")
	copyTestFile(t, filepath.Join(testData, "bird.jpg"), withExif)
	withoutExif := filepath.Join(dir, "stripped.jpg")
	copyTestFile(t, filepath.Join(testData, "stripped.jpg"), withoutExif)
	// Noon, so the day stays the same in every time zone the test may run in.
	fileDate := time.Date(2025, 9, 1, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(withoutExif, fileDate, fileDate); err != nil {
		t.Fatal(err)
	}

	album := models.Album{Title: "album", Path: dir}
	if err := db.Create(&album).Error; err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	otherFile := filepath.Join(otherDir, "bird.jpg")
	copyTestFile(t, filepath.Join(testData, "bird.jpg"), otherFile)
	otherAlbum := models.Album{Title: "other album", Path: otherDir}
	if err := db.Create(&otherAlbum).Error; err != nil {
		t.Fatal(err)
	}

	mediaWithExif := staleMedia(t, db, album.ID, withExif)
	mediaWithoutExif := staleMedia(t, db, album.ID, withoutExif)
	missing := staleMedia(t, db, album.ID, filepath.Join(dir, "gone.jpg"))
	// A stale media in another album must not be touched.
	untouched := staleMedia(t, db, otherAlbum.ID, otherFile)

	refreshed, failed, err := scanner.RefreshAlbumMetadata(db, album.ID)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed != 2 || failed != 1 {
		t.Errorf("refreshed, failed = %d, %d, want 2, 1", refreshed, failed)
	}

	day := func(d time.Time) string { return d.Format("2006-01-02") }

	t.Run("EXIF date wins and the EXIF row is updated in place", func(t *testing.T) {
		got := reloadMedia(t, db, mediaWithExif.ID)
		if got.ExifID == nil || *got.ExifID != *mediaWithExif.ExifID {
			t.Errorf("exif id = %v, want the old row %d", got.ExifID, *mediaWithExif.ExifID)
		}
		if day(got.DateShot) != "2012-05-06" {
			t.Errorf("date shot = %v, want 2012-05-06 from the EXIF data", got.DateShot)
		}
		if got.Exif.Camera == nil || *got.Exif.Camera != "Canon EOS 600D" {
			t.Errorf("camera = %v, want the one from the file", got.Exif.Camera)
		}
	})

	t.Run("without an EXIF date the file date counts and stale values go", func(t *testing.T) {
		got := reloadMedia(t, db, mediaWithoutExif.ID)
		if day(got.DateShot) != "2025-09-01" {
			t.Errorf("date shot = %v, want the file date 2025-09-01", got.DateShot)
		}
		if got.Exif == nil {
			t.Fatal("exif row was dropped")
		}
		if got.Exif.Camera != nil {
			t.Errorf("camera = %q, want it cleared, the file has none", *got.Exif.Camera)
		}
	})

	t.Run("a missing file keeps its old values", func(t *testing.T) {
		got := reloadMedia(t, db, missing.ID)
		if day(got.DateShot) != "2026-12-18" {
			t.Errorf("date shot = %v, want it unchanged", got.DateShot)
		}
	})

	t.Run("media of other albums are not touched", func(t *testing.T) {
		got := reloadMedia(t, db, untouched.ID)
		if day(got.DateShot) != "2026-12-18" {
			t.Errorf("date shot = %v, want it unchanged", got.DateShot)
		}
		if got.Exif.Camera == nil || *got.Exif.Camera != "stale camera" {
			t.Errorf("camera = %v, want it unchanged", got.Exif.Camera)
		}
	})
}

func TestRefreshMediaMetadataRecreatesMissingExifRow(t *testing.T) {
	test_utils.FilesystemTest(t)
	db := test_utils.DatabaseTest(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "bird.jpg")
	copyTestFile(t, "./externaltools/exif/test_data/bird.jpg", path)

	album := models.Album{Title: "album", Path: dir}
	if err := db.Create(&album).Error; err != nil {
		t.Fatal(err)
	}

	// No EXIF row at all, as for a media whose EXIF parsing failed on scan.
	media := models.Media{
		Title: "bird.jpg", Path: path, AlbumID: album.ID,
		Type: models.MediaTypePhoto, DateShot: time.Now(),
	}
	if err := db.Create(&media).Error; err != nil {
		t.Fatal(err)
	}

	if err := scanner.RefreshMediaMetadata(db, &media); err != nil {
		t.Fatal(err)
	}

	got := reloadMedia(t, db, media.ID)
	if got.Exif == nil || got.Exif.Camera == nil || *got.Exif.Camera != "Canon EOS 600D" {
		t.Fatalf("exif = %+v, want a new row with the camera from the file", got.Exif)
	}
	if got.DateShot.Format("2006-01-02") != "2012-05-06" {
		t.Errorf("date shot = %v, want 2012-05-06", got.DateShot)
	}
	if media.ExifID == nil || *media.ExifID != *got.ExifID {
		t.Errorf("in-memory exif id = %v, want %v", media.ExifID, *got.ExifID)
	}
}
