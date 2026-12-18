import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ActivityView from './ActivityView';
import { makeApplyLogEntry, makeTask } from '../test/fixtures';

const mockApi = vi.hoisted(() => ({
  listTasks: vi.fn(),
  getApplyLog: vi.fn(),
  cancelTask: vi.fn(),
}));

vi.mock('../lib/api', () => ({ api: mockApi }));

describe('ActivityView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.listTasks.mockResolvedValue([
      makeTask({
        id: 5,
        type: 'scrape',
        state: 'running',
        progressDone: 2,
        progressTotal: 4,
        message: 'Scraping',
      }),
      makeTask({ id: 4, type: 'scan', state: 'succeeded', progressDone: 1, progressTotal: 1 }),
      makeTask({ id: 3, type: 'apply', state: 'failed', error: 'quota exceeded' }),
    ]);
    mockApi.getApplyLog.mockResolvedValue([makeApplyLogEntry()]);
    mockApi.cancelTask.mockResolvedValue(makeTask({ id: 5, type: 'scrape', state: 'cancelled' }));
  });

  it('renders tasks and audit entries and cancels active tasks', async () => {
    const user = userEvent.setup();
    const onLibraryChanged = vi.fn();
    render(<ActivityView refreshKey={0} onLibraryChanged={onLibraryChanged} />);

    expect(await screen.findByText('Metadata scrape')).toBeInTheDocument();
    expect(screen.getByText(/2 \/ 4/)).toBeInTheDocument();
    expect(screen.getByText('quota exceeded')).toBeInTheDocument();
    expect(screen.getByText('DemoQuest (USA).nes')).toBeInTheDocument();
    expect(screen.getByText('gamelist.xml.bak.123')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Cancel task' }));
    expect(mockApi.cancelTask).toHaveBeenCalledWith(5);
    await waitFor(() => expect(onLibraryChanged).toHaveBeenCalled());
  });

  it('shows empty states and errors', async () => {
    mockApi.listTasks.mockResolvedValueOnce([]);
    mockApi.getApplyLog.mockResolvedValueOnce([]);
    const view = render(<ActivityView refreshKey={0} onLibraryChanged={vi.fn()} />);
    expect(await screen.findByText('No tasks yet.')).toBeInTheDocument();
    expect(screen.getByText('No gamelist changes applied yet.')).toBeInTheDocument();
    view.unmount();

    mockApi.listTasks.mockRejectedValueOnce(new Error('database locked'));
    render(<ActivityView refreshKey={0} onLibraryChanged={vi.fn()} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('database locked');
  });
});
