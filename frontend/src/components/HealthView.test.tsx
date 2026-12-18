import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import HealthView from './HealthView';
import { makeHealthReport } from '../test/fixtures';

const mockApi = vi.hoisted(() => ({ getHealth: vi.fn() }));
vi.mock('../lib/api', () => ({ api: mockApi }));

describe('HealthView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockApi.getHealth.mockResolvedValue(makeHealthReport());
  });

  it('renders severity counts and filters issues', async () => {
    const user = userEvent.setup();
    render(<HealthView refreshKey={0} />);
    expect(
      await screen.findByText('Match needs review before it can be applied.'),
    ).toBeInTheDocument();
    expect(screen.getByText('No matched metadata yet.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /All issues/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^warning/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^info/ })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /^warning/ }));
    expect(screen.queryByText('No matched metadata yet.')).not.toBeInTheDocument();
    expect(screen.getByText('Match needs review before it can be applied.')).toBeInTheDocument();
  });

  it('refreshes the report and shows truncation notices', async () => {
    const user = userEvent.setup();
    mockApi.getHealth.mockResolvedValue({ ...makeHealthReport(), truncated: true });
    render(<HealthView refreshKey={0} />);
    expect(await screen.findByText('Showing first 2')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Refresh report' }));
    expect(mockApi.getHealth).toHaveBeenCalledTimes(2);
  });

  it('handles errors and empty reports', async () => {
    mockApi.getHealth.mockRejectedValueOnce(new Error('health unavailable'));
    const view = render(<HealthView refreshKey={0} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('health unavailable');
    view.unmount();

    mockApi.getHealth.mockResolvedValue({
      ...makeHealthReport(),
      issues: [],
      counts: { error: 0, warning: 0, info: 0 },
      totalIssues: 0,
    });
    render(<HealthView refreshKey={0} />);
    expect(await screen.findByText('No issues in this category.')).toBeInTheDocument();
  });
});
