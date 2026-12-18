package resolvers

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/photoview/photoview/api/graphql/auth"
	"github.com/photoview/photoview/api/graphql/models"
	"github.com/photoview/photoview/api/test_utils"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestScanAlbumAuthorization(t *testing.T) {
	db := test_utils.DatabaseTest(t)

	// The real queue starts a background worker on first use and walks the
	// filesystem; this test only cares who gets past the permission check.
	queued := make([]int, 0)
	origAddAlbumToQueue := addAlbumToQueue
	addAlbumToQueue = func(album *models.Album) error {
		queued = append(queued, album.ID)
		return nil
	}
	t.Cleanup(func() { addAlbumToQueue = origAddAlbumToQueue })

	album := models.Album{Title: "scan_album", Path: "/photos/scan_album"}
	assert.NoError(t, db.Save(&album).Error)

	owner, err := models.RegisterUser(db, "scan_owner", nil, false)
	assert.NoError(t, err)
	assert.NoError(t, db.Model(&owner).Association("Albums").Append(&album))

	stranger, err := models.RegisterUser(db, "scan_stranger", nil, false)
	assert.NoError(t, err)

	admin, err := models.RegisterUser(db, "scan_admin", nil, true)
	assert.NoError(t, err)

	r := &mutationResolver{Resolver: &Resolver{database: db}}

	t.Run("the album's owner may rescan it", func(t *testing.T) {
		queued = queued[:0]

		result, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), owner), album.ID, nil)
		assert.NoError(t, err)
		if assert.NotNil(t, result) {
			assert.True(t, result.Success)
		}
		assert.Equal(t, []int{album.ID}, queued)
	})

	t.Run("a user without access may not", func(t *testing.T) {
		queued = queued[:0]

		_, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), stranger), album.ID, nil)
		assert.Error(t, err)
		assert.Empty(t, queued, "a denied request must not reach the queue")
	})

	t.Run("an admin may rescan any album", func(t *testing.T) {
		queued = queued[:0]

		_, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), admin), album.ID, nil)
		assert.NoError(t, err)
		assert.Equal(t, []int{album.ID}, queued)
	})

	t.Run("an unauthenticated request is refused", func(t *testing.T) {
		_, err := r.ScanAlbum(context.Background(), album.ID, nil)
		assert.Error(t, err)
	})
}

func TestScanAlbumOnlyNewSubAlbums(t *testing.T) {
	db := test_utils.DatabaseTest(t)

	queuedNew := make([]int, 0)
	newAlbums := 0
	var newErr error
	origAddNew := addNewSubAlbumsToQueue
	addNewSubAlbumsToQueue = func(album *models.Album) (int, error) {
		queuedNew = append(queuedNew, album.ID)
		return newAlbums, newErr
	}
	origAddAlbum := addAlbumToQueue
	addAlbumToQueue = func(*models.Album) error {
		t.Error("onlyNewSubAlbums must not rescan the whole album")
		return nil
	}
	t.Cleanup(func() {
		addNewSubAlbumsToQueue = origAddNew
		addAlbumToQueue = origAddAlbum
	})

	album := models.Album{Title: "scan_new_album", Path: "/photos/scan_new_album"}
	assert.NoError(t, db.Save(&album).Error)

	owner, err := models.RegisterUser(db, "scan_new_owner", nil, false)
	assert.NoError(t, err)
	assert.NoError(t, db.Model(&owner).Association("Albums").Append(&album))
	stranger, err := models.RegisterUser(db, "scan_new_stranger", nil, false)
	assert.NoError(t, err)

	r := &mutationResolver{Resolver: &Resolver{database: db}}
	only := true

	t.Run("new sub-albums are queued", func(t *testing.T) {
		queuedNew, newAlbums, newErr = queuedNew[:0], 2, nil

		result, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), owner), album.ID, &only)
		assert.NoError(t, err)
		assert.Equal(t, []int{album.ID}, queuedNew)
		if assert.NotNil(t, result) {
			assert.True(t, result.Success)
			assert.False(t, result.Finished)
			assert.Equal(t, "Scanner started, 2 new sub-albums found", *result.Message)
		}
	})

	t.Run("no new sub-albums still scans the album itself", func(t *testing.T) {
		queuedNew, newAlbums, newErr = queuedNew[:0], 0, nil

		result, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), owner), album.ID, &only)
		assert.NoError(t, err)
		assert.Equal(t, []int{album.ID}, queuedNew)
		if assert.NotNil(t, result) {
			assert.True(t, result.Success)
			assert.False(t, result.Finished)
			assert.Equal(t, "Scanner started, 0 new sub-albums found", *result.Message)
		}
	})

	t.Run("failures are reported", func(t *testing.T) {
		queuedNew, newAlbums, newErr = queuedNew[:0], 1, errors.New("could not read album directory")

		result, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), owner), album.ID, &only)
		assert.NoError(t, err)
		if assert.NotNil(t, result) {
			assert.False(t, result.Success)
			assert.Contains(t, *result.Message, "could not read album directory")
		}
	})

	t.Run("a user without access may not", func(t *testing.T) {
		queuedNew = queuedNew[:0]

		_, err := r.ScanAlbum(auth.AddUserToContext(context.Background(), stranger), album.ID, &only)
		assert.Error(t, err)
		assert.Empty(t, queuedNew)
	})
}

func TestScanAlbumReportsFailures(t *testing.T) {
	db := test_utils.DatabaseTest(t)

	admin, err := models.RegisterUser(db, "scan_fail_admin", nil, true)
	assert.NoError(t, err)
	ctx := auth.AddUserToContext(context.Background(), admin)

	r := &mutationResolver{Resolver: &Resolver{database: db}}

	t.Run("an album that does not exist", func(t *testing.T) {
		result, err := r.ScanAlbum(ctx, 987654, nil)
		assert.Error(t, err)
		assert.Nil(t, result)
	})

	t.Run("a sub-album that could not be queued", func(t *testing.T) {
		// Albums the scanner could read are queued, so the scan did start -
		// but the failure has to reach the user instead of a clean
		// "Scanner started". Same reading as ScanUser since #1469.
		origAddAlbumToQueue := addAlbumToQueue
		addAlbumToQueue = func(*models.Album) error { return errors.New("album directory does not exist") }
		t.Cleanup(func() { addAlbumToQueue = origAddAlbumToQueue })

		album := models.Album{Title: "scan_fail_album", Path: "/photos/scan_fail_album"}
		assert.NoError(t, db.Save(&album).Error)

		result, err := r.ScanAlbum(ctx, album.ID, nil)
		assert.NoError(t, err)
		if assert.NotNil(t, result) {
			assert.False(t, result.Success, "a failed sub-album is not a clean start")
			assert.Contains(t, *result.Message, "album directory does not exist")
		}
	})
}

func TestScannerQueueVisibilityAndCancel(t *testing.T) {
	db := test_utils.DatabaseTest(t)

	ownedAlbum := models.Album{Title: "owned", Path: "/photos/owned"}
	assert.NoError(t, db.Save(&ownedAlbum).Error)
	// Owned through its parent only, the way OwnsAlbum allows.
	ownedChild := models.Album{Title: "owned child", Path: "/photos/owned/child", ParentAlbumID: &ownedAlbum.ID}
	assert.NoError(t, db.Save(&ownedChild).Error)
	foreignAlbum := models.Album{Title: "foreign", Path: "/photos/foreign"}
	assert.NoError(t, db.Save(&foreignAlbum).Error)
	foreignQueued := make([]models.Album, 3)
	for i := range foreignQueued {
		foreignQueued[i] = models.Album{Title: "foreign queued", Path: fmt.Sprintf("/photos/foreign/%d", i)}
		assert.NoError(t, db.Save(&foreignQueued[i]).Error)
	}

	owner, err := models.RegisterUser(db, "queue_owner", nil, false)
	assert.NoError(t, err)
	assert.NoError(t, db.Model(&owner).Association("Albums").Append(&ownedAlbum))

	admin, err := models.RegisterUser(db, "queue_admin", nil, true)
	assert.NoError(t, err)

	origStatus := getScannerQueueStatus
	getScannerQueueStatus = func() ([]models.ScannerQueueItem, []int) {
		items := []models.ScannerQueueItem{
			{Album: &ownedAlbum, Status: models.ScannerJobStatusRunning},
			{Album: &foreignAlbum, Status: models.ScannerJobStatusQueued},
			{Album: &ownedChild, Status: models.ScannerJobStatusQueued},
		}
		for i := range foreignQueued {
			items = append(items, models.ScannerQueueItem{Album: &foreignQueued[i], Status: models.ScannerJobStatusQueued})
		}
		return items, []int{ownedChild.ID, foreignAlbum.ID, foreignQueued[0].ID}
	}
	t.Cleanup(func() { getScannerQueueStatus = origStatus })

	cancelled := make([]int, 0)
	origCancel := cancelScanJob
	cancelScanJob = func(albumID int) bool {
		cancelled = append(cancelled, albumID)
		return true
	}
	t.Cleanup(func() { cancelScanJob = origCancel })

	var cancelledSet map[int]struct{}
	origCancelJobs := cancelScanJobs
	cancelScanJobs = func(albumIDs map[int]struct{}) int {
		cancelledSet = albumIDs
		return 2
	}
	t.Cleanup(func() { cancelScanJobs = origCancelJobs })

	allCancelled := 0
	origCancelAll := cancelAllScanJobs
	cancelAllScanJobs = func() int {
		allCancelled++
		return 7
	}
	t.Cleanup(func() { cancelAllScanJobs = origCancelAll })

	q := &queryResolver{Resolver: &Resolver{database: db}}
	m := &mutationResolver{Resolver: &Resolver{database: db}}

	albumIDs := func(status *models.ScannerQueueStatus) []int {
		ids := make([]int, 0, len(status.Jobs))
		for _, job := range status.Jobs {
			ids = append(ids, job.Album.ID)
		}
		return ids
	}

	t.Run("a user only sees, and counts, jobs for albums they own", func(t *testing.T) {
		status, err := q.ScannerQueueStatus(auth.AddUserToContext(context.Background(), owner), 20)
		assert.NoError(t, err)
		assert.Equal(t, []int{ownedAlbum.ID, ownedChild.ID}, albumIDs(status))
		assert.Equal(t, models.ScannerJobStatusRunning, status.Jobs[0].Status)
		assert.Equal(t, 1, status.RunningCount)
		assert.Equal(t, 1, status.QueuedCount)
		assert.Equal(t, 1, status.FinishedCount)
	})

	t.Run("a user who owns nothing sees nothing", func(t *testing.T) {
		stranger, err := models.RegisterUser(db, "queue_stranger", nil, false)
		assert.NoError(t, err)

		status, err := q.ScannerQueueStatus(auth.AddUserToContext(context.Background(), stranger), 20)
		assert.NoError(t, err)
		assert.Empty(t, status.Jobs)
		assert.Zero(t, status.RunningCount+status.QueuedCount+status.FinishedCount)
	})

	t.Run("an admin sees every job", func(t *testing.T) {
		status, err := q.ScannerQueueStatus(auth.AddUserToContext(context.Background(), admin), 20)
		assert.NoError(t, err)
		assert.Len(t, status.Jobs, 6)
		assert.Equal(t, 1, status.RunningCount)
		assert.Equal(t, 5, status.QueuedCount)
		assert.Equal(t, 3, status.FinishedCount)
	})

	t.Run("queued jobs past the limit are counted but not listed", func(t *testing.T) {
		status, err := q.ScannerQueueStatus(auth.AddUserToContext(context.Background(), admin), 2)
		assert.NoError(t, err)
		assert.Equal(t, []int{ownedAlbum.ID, foreignAlbum.ID, ownedChild.ID}, albumIDs(status),
			"running jobs are always listed, then the first queued ones")
		assert.Equal(t, 5, status.QueuedCount)

		status, err = q.ScannerQueueStatus(auth.AddUserToContext(context.Background(), admin), 0)
		assert.NoError(t, err)
		assert.Equal(t, []int{ownedAlbum.ID}, albumIDs(status))
		assert.Equal(t, 5, status.QueuedCount)
	})

	t.Run("a limit out of range is refused", func(t *testing.T) {
		for _, limit := range []int{-1, maxQueuedLimit + 1} {
			_, err := q.ScannerQueueStatus(auth.AddUserToContext(context.Background(), admin), limit)
			assert.Error(t, err, "limit %d", limit)
		}
	})

	t.Run("cancelling someone else's job is refused", func(t *testing.T) {
		cancelled = cancelled[:0]

		_, err := m.CancelScanJob(auth.AddUserToContext(context.Background(), owner), foreignAlbum.ID)
		assert.Error(t, err)
		assert.Empty(t, cancelled, "a denied request must not reach the queue")
	})

	t.Run("an owner and an admin can cancel a job", func(t *testing.T) {
		for _, test := range []struct {
			user  *models.User
			album models.Album
		}{{owner, ownedChild}, {admin, foreignAlbum}} {
			cancelled = cancelled[:0]

			ok, err := m.CancelScanJob(auth.AddUserToContext(context.Background(), test.user), test.album.ID)
			assert.NoError(t, err)
			assert.True(t, ok)
			assert.Equal(t, []int{test.album.ID}, cancelled)
		}
	})

	t.Run("cancelling the job of an unknown album fails", func(t *testing.T) {
		cancelled = cancelled[:0]

		_, err := m.CancelScanJob(auth.AddUserToContext(context.Background(), admin), 999999)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
		assert.Empty(t, cancelled)
	})

	t.Run("without a user nothing is shown or cancelled", func(t *testing.T) {
		cancelled, cancelledSet, allCancelled = cancelled[:0], nil, 0

		_, err := q.ScannerQueueStatus(context.Background(), 20)
		assert.ErrorIs(t, err, auth.ErrUnauthorized)
		_, err = m.CancelScanJob(context.Background(), ownedAlbum.ID)
		assert.ErrorIs(t, err, auth.ErrUnauthorized)
		_, err = m.CancelAllScanJobs(context.Background())
		assert.ErrorIs(t, err, auth.ErrUnauthorized)

		assert.Empty(t, cancelled)
		assert.Nil(t, cancelledSet)
		assert.Zero(t, allCancelled)
	})

	t.Run("a failed ownership lookup shows and cancels nothing", func(t *testing.T) {
		cancelledSet, allCancelled = nil, 0

		// The database refuses to run a query under a cancelled context.
		ctx, cancel := context.WithCancel(auth.AddUserToContext(context.Background(), owner))
		cancel()

		status, err := q.ScannerQueueStatus(ctx, 20)
		assert.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, status)
		_, err = m.CancelAllScanJobs(ctx)
		assert.ErrorIs(t, err, context.Canceled)

		assert.Nil(t, cancelledSet)
		assert.Zero(t, allCancelled)
	})

	t.Run("cancel all only reaches a user's own jobs", func(t *testing.T) {
		count, err := m.CancelAllScanJobs(auth.AddUserToContext(context.Background(), owner))
		assert.NoError(t, err)
		assert.Equal(t, 2, count)
		assert.Equal(t, map[int]struct{}{ownedAlbum.ID: {}, ownedChild.ID: {}}, cancelledSet)
		assert.Zero(t, allCancelled, "a non-admin must not clear the whole queue")
	})

	t.Run("an admin clears the whole queue in one go", func(t *testing.T) {
		count, err := m.CancelAllScanJobs(auth.AddUserToContext(context.Background(), admin))
		assert.NoError(t, err)
		assert.Equal(t, 7, count)
		assert.Equal(t, 1, allCancelled)
	})
}
