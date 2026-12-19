import React from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MockedProvider, MockedResponse } from '@apollo/client/testing'
import {
  SidebarAlbumMetadata,
  REFRESH_ALBUM_METADATA_MUTATION,
} from './SidebarAlbumMetadata'

const refreshMock = (
  outcome: { refreshed: number; failed: number } | Error
): MockedResponse => ({
  request: {
    query: REFRESH_ALBUM_METADATA_MUTATION,
    variables: { albumId: '7' },
  },
  // Long enough to look at the button while the request is out.
  delay: 100,
  ...(outcome instanceof Error
    ? { error: outcome }
    : {
        result: {
          data: {
            refreshAlbumMetadata: {
              __typename: 'MetadataRefreshResult',
              ...outcome,
            },
          },
        },
      }),
})

const button = () =>
  screen.getByRole('button', { name: 'Read dates and EXIF data again' })

const renderWith = (mocks: MockedResponse[]) =>
  render(
    <MockedProvider mocks={mocks} addTypename={false}>
      <SidebarAlbumMetadata id="7" />
    </MockedProvider>
  )

test('refreshes the album and reports how many media were updated', async () => {
  renderWith([refreshMock({ refreshed: 5, failed: 0 })])

  await userEvent.click(button())
  // Disabled while the request is out, so it cannot run twice at once.
  expect(button()).toBeDisabled()
  expect(screen.getByRole('status')).toHaveTextContent('Reading metadata...')

  expect(await screen.findByText('Updated 5 media')).toBeInTheDocument()
  expect(button()).toBeEnabled()
})

test('says how many files could not be read', async () => {
  renderWith([refreshMock({ refreshed: 3, failed: 2 })])

  await userEvent.click(button())

  expect(
    await screen.findByText('Updated 3 media, 2 could not be read')
  ).toBeInTheDocument()
})

test('a failed request is reported and gives the button back', async () => {
  renderWith([refreshMock(new Error('unauthorized'))])

  await userEvent.click(button())

  expect(await screen.findByText('Reading metadata failed')).toBeInTheDocument()
  expect(button()).toBeEnabled()
})
