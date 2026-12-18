import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ReviewView from './ReviewView';
import { makeDetail, makeROM } from '../test/fixtures';
import type { ROM } from '../lib/api';

const mockApi = vi.hoisted(() => ({
  listROMs: vi.fn(),
  getROMDetail: vi.fn(),
  resolveMatch: vi.fn(),
  rejectMatch: vi.fn(),
}));

vi.mock('../lib/api', () => ({ api: mockApi }));

function ambiguousROM(): ROM {
  return makeROM({
    id: 2,
    displayName: 'Twin Quest (USA)',
    relativePath: 'Twin Quest (USA).nes',
    matchStatus: 'ambiguous',
    matchScore: 1,
    metadata: undefined,
    candidates: [
      {
        Candidate: {
          ProviderID: 'mock',
          GameID: '20',
          SystemID: 'nes',
          Title: 'Twin Quest A',
          AltTitles: ['Twin Quest'],
          Regions: ['usa'],
          ReleaseDate: '1991-01-01',
          Developer: 'Demo Studio',
          Publisher: 'Demo Publishing',
          Genre: 'Action',
          Players: '1',
          Rating: '0.8',
          Description: 'First twin.',
          Media: {},
          MatchScore: 1,
          MatchedTitle: 'Twin Quest',
          MatchedByAlias: false,
        },
        Score: 1,
      },
      {
        Candidate: {
          ProviderID: 'mock',
          GameID: '21',
          SystemID: 'nes',
          Title: 'Twin Quest B',
          AltTitles: [],
          Regions: ['europe'],
          ReleaseDate: '',
          Developer: '',
          Publisher: '',
          Genre: '',
          Players: '',
          Rating: '',
          Description: '',
          Media: {},
          MatchScore: 1,
          MatchedTitle: 'Twin Quest',
          MatchedByAlias: false,
        },
        Score: 0.9,
      },
    ],
  });
}

describe('ReviewView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.listROMs.mockResolvedValue({ roms: [ambiguousROM()], total: 1 });
    mockApi.getROMDetail.mockResolvedValue(makeDetail(ambiguousROM()));
    mockApi.resolveMatch.mockResolvedValue(ambiguousROM());
    mockApi.rejectMatch.mockResolvedValue(ambiguousROM());
  });

  it('lists uncertain ROMs and applies a chosen candidate', async () => {
    const user = userEvent.setup();
    const onLibraryChanged = vi.fn();
    render(<ReviewView refreshKey={0} onLibraryChanged={onLibraryChanged} />);

    expect(await screen.findByText('Twin Quest A')).toBeInTheDocument();
    expect(screen.getByText('Twin Quest B')).toBeInTheDocument();
    expect(screen.getByText('First twin.')).toBeInTheDocument();
    expect(screen.getByText(/Also known as: Twin Quest/)).toBeInTheDocument();
    expect(mockApi.listROMs).toHaveBeenCalledWith(
      expect.objectContaining({ matchStatus: 'ambiguous', limit: 200, offset: 0 }),
    );

    const useButtons = screen.getAllByRole('button', { name: 'Use this match' });
    await user.click(useButtons[0]);
    expect(mockApi.resolveMatch).toHaveBeenCalledWith(2, '20');
    await waitFor(() => expect(onLibraryChanged).toHaveBeenCalled());
  });

  it('rejects a match', async () => {
    const user = userEvent.setup();
    const onLibraryChanged = vi.fn();
    render(<ReviewView refreshKey={0} onLibraryChanged={onLibraryChanged} />);
    await screen.findByText('Twin Quest A');
    await user.click(screen.getByRole('button', { name: 'Reject match' }));
    expect(mockApi.rejectMatch).toHaveBeenCalledWith(2);
    await waitFor(() => expect(onLibraryChanged).toHaveBeenCalled());
  });

  it('switches queue filter and shows empty states', async () => {
    const user = userEvent.setup();
    mockApi.listROMs.mockResolvedValueOnce({ roms: [ambiguousROM()], total: 1 });
    mockApi.listROMs.mockResolvedValueOnce({ roms: [], total: 0 });
    render(<ReviewView refreshKey={0} onLibraryChanged={vi.fn()} />);
    await screen.findByText('Twin Quest A');
    await user.selectOptions(screen.getByLabelText('Review queue filter'), 'none');
    expect(await screen.findByText('No ROMs without a match.')).toBeInTheDocument();
    expect(mockApi.listROMs).toHaveBeenLastCalledWith(
      expect.objectContaining({ matchStatus: 'none' }),
    );
  });

  it('surfaces action errors', async () => {
    const user = userEvent.setup();
    mockApi.resolveMatch.mockRejectedValue(new Error('provider unavailable'));
    render(<ReviewView refreshKey={0} onLibraryChanged={vi.fn()} />);
    await screen.findByText('Twin Quest A');
    await user.click(screen.getAllByRole('button', { name: 'Use this match' })[0]);
    expect(await screen.findByRole('alert')).toHaveTextContent('provider unavailable');
  });
});
