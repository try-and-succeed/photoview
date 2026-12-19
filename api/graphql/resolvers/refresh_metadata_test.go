package resolvers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoview/photoview/api/graphql/auth"
	"github.com/photoview/photoview/api/graphql/models"
	"github.com/photoview/photoview/api/test_utils"
)

func TestRefreshAlbumMetadataAccess(t *testing.T) {
	db := test_utils.DatabaseTest(t)
	resolver := &mutationResolver{Resolver: &Resolver{database: db}}

	password := "1234"
	owner, err := models.RegisterUser(db, "owner", &password, false)
	require.NoError(t, err)
	stranger, err := models.RegisterUser(db, "stranger", &password, false)
	require.NoError(t, err)
	admin, err := models.RegisterUser(db, "admin", &password, true)
	require.NoError(t, err)

	root := models.Album{Title: "root", Path: "/photos"}
	require.NoError(t, db.Save(&root).Error)
	require.NoError(t, db.Model(owner).Association("Albums").Append(&root))
	// Owned through its parent only, like every sub-album after a scan.
	sub := models.Album{Title: "sub", Path: "/photos/sub", ParentAlbumID: &root.ID}
	require.NoError(t, db.Save(&sub).Error)

	// The file does not exist, so the refresh counts it as failed and leaves
	// the row alone: enough to see that the call got through.
	media := models.Media{Title: "photo.jpg", Path: "/photos/sub/photo.jpg", AlbumID: sub.ID}
	require.NoError(t, db.Save(&media).Error)

	call := func(user *models.User, albumID int) (*models.MetadataRefreshResult, error) {
		ctx := context.Background()
		if user != nil {
			ctx = auth.AddUserToContext(ctx, user)
		}
		return resolver.RefreshAlbumMetadata(ctx, albumID)
	}

	t.Run("owner of a parent album may refresh", func(t *testing.T) {
		result, err := call(owner, sub.ID)
		require.NoError(t, err)
		assert.Equal(t, &models.MetadataRefreshResult{Refreshed: 0, Failed: 1}, result)
	})

	t.Run("admin may refresh any album", func(t *testing.T) {
		_, err := call(admin, sub.ID)
		require.NoError(t, err)
	})

	t.Run("another user is refused", func(t *testing.T) {
		_, err := call(stranger, sub.ID)
		assert.ErrorIs(t, err, auth.ErrUnauthorized)
	})

	t.Run("an unknown album looks like a foreign one", func(t *testing.T) {
		_, err := call(stranger, sub.ID+1000)
		assert.ErrorIs(t, err, auth.ErrUnauthorized)
	})

	t.Run("no user is refused", func(t *testing.T) {
		_, err := call(nil, sub.ID)
		assert.ErrorIs(t, err, auth.ErrUnauthorized)
	})
}
