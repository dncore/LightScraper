import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import LibraryView from './LibraryView';
import { makeDetail, makeProvider, makeROM, makeState, makeTask } from '../test/fixtures';

const mockApi = vi.hoisted(() => ({
  chooseROMRoot: vi.fn(),
  startScan: vi.fn(),
  startScrape: vi.fn(),
  startApply: vi.fn(),
  listROMs: vi.fn(),
  getROMDetail: vi.fn(),
}));

vi.mock('../lib/api', () => ({ api: mockApi }));

const baseProps = {
  activeTask: null,
  refreshKey: 0,
  onStateChanged: vi.fn(),
  onTaskStarted: vi.fn(),
};

describe('LibraryView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.listROMs.mockResolvedValue({ roms: [makeROM()], total: 1 });
    mockApi.getROMDetail.mockResolvedValue(makeDetail(makeROM()));
    mockApi.startScan.mockResolvedValue(makeTask({ id: 1, type: 'scan', state: 'queued' }));
    mockApi.startScrape.mockResolvedValue(makeTask({ id: 2, type: 'scrape', state: 'queued' }));
    mockApi.startApply.mockResolvedValue(makeTask({ id: 3, type: 'apply', state: 'queued' }));
    mockApi.chooseROMRoot.mockResolvedValue('/picked/roms');
  });

  it('shows systems and ROM detail, and switches systems', async () => {
    const user = userEvent.setup();
    render(<LibraryView {...baseProps} state={makeState()} />);
    expect(await screen.findByText('DemoQuest (USA)')).toBeInTheDocument();
    expect(mockApi.listROMs.mock.calls[0][0]).toEqual(
      expect.objectContaining({ systemId: 'nes', limit: 50, offset: 0 }),
    );

    await user.click(screen.getByRole('button', { name: /^snes/ }));
    await waitFor(() => {
      expect(mockApi.listROMs).toHaveBeenLastCalledWith(
        expect.objectContaining({ systemId: 'snes' }),
      );
    });

    await user.click(screen.getByRole('button', { name: 'DemoQuest (USA)' }));
    expect(await screen.findByText('Demo Studio')).toBeInTheDocument();
    expect(screen.queryByText('Entry present')).not.toBeInTheDocument();
    expect(screen.getByText('no gamelist.xml')).toBeInTheDocument();
  });

  it('starts scans, scrapes and applies with chosen options', async () => {
    const user = userEvent.setup();
    const onTaskStarted = vi.fn();
    render(<LibraryView {...baseProps} state={makeState()} onTaskStarted={onTaskStarted} />);
    await screen.findByText('DemoQuest (USA)');

    await user.click(screen.getByRole('button', { name: 'Scan library' }));
    expect(mockApi.startScan).toHaveBeenCalledWith('/roms');

    const scrapeButton = screen.getByRole('button', { name: 'Scrape nes' });
    await user.click(scrapeButton);
    expect(mockApi.startScrape).toHaveBeenCalledWith({
      systemId: 'nes',
      providerId: 'screenscraper',
      skipMatched: true,
      downloadMedia: true,
      maxImageDimension: 0,
    });

    await user.click(screen.getByLabelText('Skip already matched ROMs'));
    await user.click(screen.getByLabelText('Download media to local cache'));
    const dimension = screen.getByLabelText('Max image dimension (px, 0 = original)');
    await user.clear(dimension);
    await user.type(dimension, '512');
    await user.click(scrapeButton);
    expect(mockApi.startScrape).toHaveBeenLastCalledWith(
      expect.objectContaining({ skipMatched: false, downloadMedia: false, maxImageDimension: 512 }),
    );

    await user.click(screen.getByRole('button', { name: 'Apply to gamelist' }));
    expect(mockApi.startApply).toHaveBeenCalledWith({
      systemId: 'nes',
      overwriteFields: [],
      overwriteMedia: false,
      disableCreateMissing: false,
    });

    await user.click(screen.getByLabelText('Also overwrite selected fields'));
    await user.click(screen.getByLabelText('genre'));
    await user.click(screen.getByLabelText('Overwrite differing media files'));
    await user.click(screen.getByRole('button', { name: 'Apply to gamelist' }));
    expect(mockApi.startApply).toHaveBeenLastCalledWith(
      expect.objectContaining({
        overwriteFields: ['name', 'genre'],
        overwriteMedia: true,
      }),
    );
    expect(onTaskStarted).toHaveBeenCalled();
  });

  it('disables scraping when no provider is configured and shows summary', async () => {
    const state = makeState({
      providers: [makeProvider({ configured: false, message: 'Set credentials.' })],
      applySummary: {
        systemsProcessed: 1,
        systemsFailed: 0,
        entriesAdded: 2,
        fieldsAdded: 5,
        fieldsReplaced: 1,
        fieldsSkipped: 3,
        mediaCopied: 2,
        backups: ['/roms/nes/gamelist.xml.bak.123'],
      },
    });
    render(<LibraryView {...baseProps} state={state} />);
    expect(await screen.findByText(/No provider is configured/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Scrape nes' })).toBeDisabled();
    expect(screen.getByText('Last apply summary')).toBeInTheDocument();
    expect(screen.getByText(/gamelist\.xml\.bak\.123/)).toBeInTheDocument();
  });

  it('browses for a root and surfaces action errors', async () => {
    const user = userEvent.setup();
    mockApi.startScan.mockRejectedValue(new Error('root not readable'));
    render(<LibraryView {...baseProps} state={makeState()} />);
    await user.click(screen.getByRole('button', { name: 'Browse…' }));
    const input = screen.getByLabelText('ROM root directory');
    await waitFor(() => expect(input).toHaveValue('/picked/roms'));
    await user.click(screen.getByRole('button', { name: 'Scan library' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('root not readable');
  });

  it('validates empty root and invalid image dimension locally', async () => {
    const user = userEvent.setup();
    render(<LibraryView {...baseProps} state={makeState({ romRoot: '' })} />);
    await user.click(screen.getByRole('button', { name: 'Scan library' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Enter or choose a ROM library root directory first.',
    );

    const dimension = screen.getByLabelText('Max image dimension (px, 0 = original)');
    await user.clear(dimension);
    await user.type(dimension, '-3');
    await user.click(screen.getByRole('button', { name: 'Scrape nes' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('between 0 and 8192');
  });

  it('shows the empty library state when no systems exist', async () => {
    render(<LibraryView {...baseProps} state={makeState({ systems: [] })} />);
    expect(await screen.findByText('No systems scanned yet')).toBeInTheDocument();
    expect(mockApi.listROMs).not.toHaveBeenCalled();
  });
});
