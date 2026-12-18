export function describeError(cause: unknown): string {
  if (cause instanceof Error) {
    return cause.message;
  }
  if (typeof cause === 'string' && cause.trim() !== '') {
    return cause;
  }
  if (typeof cause === 'object' && cause !== null && 'message' in cause) {
    const message = (cause as { message?: unknown }).message;
    if (typeof message === 'string' && message.trim() !== '') {
      return message;
    }
  }
  return 'The backend did not return an error message.';
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) {
    return '—';
  }
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  const units = ['KB', 'MB', 'GB', 'TB'];
  let value = bytes / 1024;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index++;
  }
  return `${value.toFixed(value >= 100 ? 0 : 1)} ${units[index]}`;
}

export function formatTimestamp(value?: string): string {
  if (!value) {
    return '—';
  }
  const normalized = value.replace('T', ' ');
  if (normalized.length >= 16) {
    return `${normalized.slice(0, 16)} UTC`;
  }
  return value;
}

const MATCH_STATUS_LABELS: Record<string, string> = {
  '': 'Unscraped',
  auto: 'Matched',
  manual: 'Manual match',
  ambiguous: 'Needs review',
  none: 'No match',
  rejected: 'Rejected',
  error: 'Error',
};

export function matchStatusLabel(status?: string): string {
  if (!status) {
    return MATCH_STATUS_LABELS[''];
  }
  return MATCH_STATUS_LABELS[status] ?? status;
}

export function matchStatusTone(status?: string): 'ok' | 'warn' | 'bad' | 'muted' {
  switch (status) {
    case 'auto':
    case 'manual':
      return 'ok';
    case 'ambiguous':
      return 'warn';
    case 'rejected':
      return 'bad';
    case 'none':
    case '':
    default:
      return 'muted';
  }
}

const TASK_STATE_LABELS: Record<string, string> = {
  queued: 'Queued',
  running: 'Running',
  succeeded: 'Completed',
  failed: 'Failed',
  cancelled: 'Cancelled',
  interrupted: 'Interrupted (resumes)',
};

export function taskStateLabel(state?: string): string {
  if (!state) {
    return 'Unknown';
  }
  return TASK_STATE_LABELS[state] ?? state;
}

const TASK_TYPE_LABELS: Record<string, string> = {
  scan: 'Library scan',
  scrape: 'Metadata scrape',
  apply: 'Apply to gamelist',
};

export function taskTypeLabel(type?: string): string {
  if (!type) {
    return 'Task';
  }
  return TASK_TYPE_LABELS[type] ?? type;
}

export function isActiveTask(state?: string): boolean {
  return state === 'queued' || state === 'running' || state === 'interrupted';
}

export function percent(score: number): string {
  if (!Number.isFinite(score)) {
    return '0%';
  }
  return `${Math.round(Math.min(1, Math.max(0, score)) * 100)}%`;
}

const MEDIA_LABELS: Record<string, string> = {
  image: 'Screenshot',
  thumbnail: 'Thumbnail',
  marquee: 'Marquee / wheel',
  video: 'Video',
  fanart: 'Fan art',
  titleshot: 'Title screen',
  boxart: 'Box art',
  boxback: 'Box back',
  wheel: 'Wheel',
  cartridge: 'Cartridge',
  bezel: 'Bezel',
  map: 'Map',
  manual: 'Manual',
  magazine: 'Magazine',
  mix: 'Mix',
};

export function mediaLabel(type: string): string {
  return MEDIA_LABELS[type] ?? type;
}

export const OVERWRITE_FIELDS = [
  'name',
  'desc',
  'genre',
  'developer',
  'publisher',
  'releasedate',
  'players',
  'rating',
  'image',
  'thumbnail',
  'marquee',
  'video',
  'boxart',
  'boxback',
  'wheel',
  'fanart',
] as const;

export function errorSummary(summary?: {
  issues?: string[];
  systemsFailed?: number;
}): string | null {
  if (!summary) {
    return null;
  }
  if (summary.issues && summary.issues.length > 0) {
    return summary.issues[0];
  }
  if (summary.systemsFailed && summary.systemsFailed > 0) {
    return `${summary.systemsFailed} system(s) failed`;
  }
  return null;
}
