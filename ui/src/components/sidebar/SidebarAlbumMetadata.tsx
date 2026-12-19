import React from 'react'
import { useMutation, gql } from '@apollo/client'
import { useTranslation } from 'react-i18next'
import { SidebarSection, SidebarSectionTitle } from './SidebarComponents'
import {
  refreshAlbumMetadata,
  refreshAlbumMetadataVariables,
} from './__generated__/refreshAlbumMetadata'

export const REFRESH_ALBUM_METADATA_MUTATION = gql`
  mutation refreshAlbumMetadata($albumId: ID!) {
    refreshAlbumMetadata(albumId: $albumId) {
      refreshed
      failed
    }
  }
`

type SidebarAlbumMetadataProps = {
  id: string
}

// No permission check here: this sidebar only opens for a signed-in user on
// an album page, and reaching one already requires owning the album, which is
// what the mutation demands as well.
export const SidebarAlbumMetadata = ({ id }: SidebarAlbumMetadataProps) => {
  const { t } = useTranslation()

  const [refreshMetadata, { loading, data, error }] = useMutation<
    refreshAlbumMetadata,
    refreshAlbumMetadataVariables
  >(REFRESH_ALBUM_METADATA_MUTATION, {
    variables: { albumId: id },
    // The dates decide the order of the album and the timeline, so every
    // query on screen has to be read again.
    refetchQueries: 'active',
    // The error is shown below the button instead of being thrown.
    onError: () => undefined,
  })

  let status: string | null = null
  if (loading) {
    status = t('sidebar.album.metadata.running', 'Reading metadata...')
  } else if (error) {
    status = t('sidebar.album.metadata.error', 'Reading metadata failed')
  } else if (data) {
    const { refreshed, failed } = data.refreshAlbumMetadata
    status =
      failed > 0
        ? t(
            'sidebar.album.metadata.done_with_failures',
            'Updated {{refreshed}} media, {{failed}} could not be read',
            { refreshed, failed }
          )
        : t('sidebar.album.metadata.done', 'Updated {{refreshed}} media', {
            refreshed,
          })
  }

  return (
    <SidebarSection>
      <SidebarSectionTitle>
        {t('sidebar.album.metadata.title', 'Metadata')}
      </SidebarSectionTitle>
      <div>
        <p className="px-4 pb-2 text-sm text-gray-600 dark:text-gray-400">
          {t(
            'sidebar.album.metadata.description',
            'A scan reads dates and EXIF data only from new files. Read them again for the files of this album, for example after changing the date of a file.'
          )}
        </p>
        <table className="border-collapse w-full">
          <tfoot>
            <tr className="text-left border-gray-100 dark:border-dark-border2 border-b border-t">
              <td colSpan={2} className="pl-4 py-2">
                <button
                  className="disabled:opacity-50 text-green-500 font-bold uppercase text-xs"
                  disabled={loading}
                  onClick={() => {
                    refreshMetadata()
                  }}
                >
                  <span>
                    {t(
                      'sidebar.album.metadata.refresh',
                      'Read dates and EXIF data again'
                    )}
                  </span>
                </button>
                {status && (
                  <p role="status" className="text-xs mt-1">
                    {status}
                  </p>
                )}
              </td>
            </tr>
          </tfoot>
        </table>
      </div>
    </SidebarSection>
  )
}

export default SidebarAlbumMetadata
