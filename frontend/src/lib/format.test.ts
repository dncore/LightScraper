import { describe, expect, it } from 'vitest';
import {
  describeError,
  errorSummary,
  formatBytes,
  formatTimestamp,
  isActiveTask,
  matchStatusLabel,
  matchStatusTone,
  mediaLabel,
  percent,
  taskStateLabel,
  taskTypeLabel,
} from './format';

describe('format helpers', () => {
  it('formats bytes', () => {
    expect(formatBytes(-1)).toBe('—');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(2048)).toBe('2.0 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB');
    expect(formatBytes(150 * 1024 * 1024)).toBe('150 MB');
  });

  it('formats timestamps deterministically', () => {
    expect(formatTimestamp(undefined)).toBe('—');
    expect(formatTimestamp('2026-12-18T10:05:09.123Z')).toBe('2026-12-18 10:05 UTC');
    expect(formatTimestamp('short')).toBe('short');
  });

  it('maps labels and tones', () => {
    expect(matchStatusLabel('')).toBe('Unscraped');
    expect(matchStatusLabel('ambiguous')).toBe('Needs review');
    expect(matchStatusLabel('custom')).toBe('custom');
    expect(matchStatusTone('auto')).toBe('ok');
    expect(matchStatusTone('manual')).toBe('ok');
    expect(matchStatusTone('ambiguous')).toBe('warn');
    expect(matchStatusTone('rejected')).toBe('bad');
    expect(matchStatusTone('')).toBe('muted');
    expect(taskStateLabel('interrupted')).toBe('Interrupted (resumes)');
    expect(taskTypeLabel('apply')).toBe('Apply to gamelist');
    expect(taskTypeLabel('other')).toBe('other');
    expect(mediaLabel('boxart')).toBe('Box art');
    expect(mediaLabel('custom')).toBe('custom');
  });

  it('detects active tasks and computes percentages', () => {
    expect(isActiveTask('queued')).toBe(true);
    expect(isActiveTask('running')).toBe(true);
    expect(isActiveTask('interrupted')).toBe(true);
    expect(isActiveTask('succeeded')).toBe(false);
    expect(percent(0.876)).toBe('88%');
    expect(percent(2)).toBe('100%');
    expect(percent(Number.NaN)).toBe('0%');
  });

  it('describes errors and summaries', () => {
    expect(describeError(new Error('boom'))).toBe('boom');
    expect(describeError('plain')).toBe('plain');
    expect(describeError({ message: 'object message' })).toBe('object message');
    expect(describeError(null)).toContain('did not return');
    expect(errorSummary(undefined)).toBeNull();
    expect(errorSummary({ issues: ['first issue'], systemsFailed: 1 })).toBe('first issue');
    expect(errorSummary({ issues: [], systemsFailed: 2 })).toBe('2 system(s) failed');
    expect(errorSummary({ issues: [] })).toBeNull();
  });
});
