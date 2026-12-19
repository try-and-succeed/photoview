/* tslint:disable */
/* eslint-disable */
// @generated
// This file was automatically generated and should not be edited.

// ====================================================
// GraphQL mutation operation: refreshAlbumMetadata
// ====================================================

export interface refreshAlbumMetadata_refreshAlbumMetadata {
  __typename: "MetadataRefreshResult";
  /**
   * Number of media whose metadata was read again
   */
  refreshed: number;
  /**
   * Number of media whose file could not be read
   */
  failed: number;
}

export interface refreshAlbumMetadata {
  /**
   * Read the EXIF data and the date shot of every media in an album again, without
   * its sub-albums. A scan reads them only when it finds a file for the first time,
   * so a date changed in a file afterwards needs this. Faces, favorites and
   * thumbnails are kept. Caller must be an admin or own the album.
   */
  refreshAlbumMetadata: refreshAlbumMetadata_refreshAlbumMetadata;
}

export interface refreshAlbumMetadataVariables {
  albumId: string;
}
