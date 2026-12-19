package scanner

import (
	"fmt"
	"os"

	"gorm.io/gorm"

	"github.com/photoview/photoview/api/graphql/models"
	"github.com/photoview/photoview/api/log"
	"github.com/photoview/photoview/api/scanner/externaltools/exif"
)

// RefreshAlbumMetadata reads the metadata of every media in the album again
// and returns how many media were refreshed and how many failed. Sub-albums
// are not included.
//
// A scan never does this: it recognises a media by its path and reads its
// metadata only when it finds the file for the first time, so an EXIF date or
// file date changed afterwards is never picked up.
func RefreshAlbumMetadata(db *gorm.DB, albumID int) (refreshed int, failed int, err error) {
	var media []*models.Media
	if err := db.Where("album_id = ?", albumID).Order("id").Find(&media).Error; err != nil {
		return 0, 0, fmt.Errorf("get media of album %d: %w", albumID, err)
	}

	for _, m := range media {
		if err := RefreshMediaMetadata(db, m); err != nil {
			log.Warn(db.Statement.Context, "Refreshing media metadata failed", "path", m.Path, "error", err)
			failed++
			continue
		}
		refreshed++
	}

	return refreshed, failed, nil
}

// RefreshMediaMetadata reads the EXIF data and the date shot of one media
// again, the same way a scan does for a new file. The existing EXIF row is
// overwritten in place, so values that are gone from the file are cleared.
// Faces, favorites, shares and the cached thumbnails are left alone.
func RefreshMediaMetadata(db *gorm.DB, media *models.Media) error {
	stat, err := os.Stat(media.Path)
	if err != nil {
		return fmt.Errorf("read file info: %w", err)
	}

	exifData, err := exif.Parse(media.Path)
	if err != nil {
		return fmt.Errorf("parse exif data: %w", err)
	}

	// Same rule as a scan of a new file: the file date, unless the metadata
	// holds a date of its own.
	dateShot := stat.ModTime()
	if exifData.DateShot != nil {
		dateShot = *exifData.DateShot
	}

	exifID := media.ExifID
	err = db.Transaction(func(tx *gorm.DB) error {
		if exifID != nil {
			// Select("*") writes the empty fields too, so a value removed
			// from the file does not survive in the database.
			result := tx.Model(&models.MediaEXIF{}).
				Where("id = ?", *exifID).
				Select("*").
				Omit("id", "created_at").
				Updates(exifData)
			if result.Error != nil {
				return fmt.Errorf("update exif data: %w", result.Error)
			}
			// MySQL counts only changed rows, but updated_at always changes,
			// so no row means the EXIF row itself is gone.
			if result.RowsAffected == 0 {
				exifID = nil
			}
		}

		if exifID == nil {
			if err := tx.Create(exifData).Error; err != nil {
				return fmt.Errorf("create exif data: %w", err)
			}
			exifID = &exifData.ID
		}

		if err := tx.Model(&models.Media{}).
			Where("id = ?", media.ID).
			Updates(map[string]any{"exif_id": *exifID, "date_shot": dateShot}).Error; err != nil {
			return fmt.Errorf("update media: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	// Only once the database holds the new values.
	exifData.ID = *exifID
	media.ExifID = exifID
	media.Exif = exifData
	media.DateShot = dateShot

	return nil
}
