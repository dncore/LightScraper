import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import SettingsView from './SettingsView';
import { makeAppInfo, makePing, makeProvider } from '../test/fixtures';

describe('SettingsView', () => {
  it('shows app status, providers and privacy guarantees without secrets', () => {
    render(
      <SettingsView
        info={makeAppInfo({ version: '0.1.0', commit: '1234567890' })}
        ping={makePing()}
        providers={[
          makeProvider(),
          makeProvider({
            id: 'mock',
            name: 'Mock',
            configured: false,
            requiresCredentials: false,
            message: 'Offline catalog.',
          }),
        ]}
        heartbeat={{ sequence: 7, version: '0.1.0' }}
        connection="connected"
      />,
    );
    expect(screen.getByText('0.1.0')).toBeInTheDocument();
    expect(screen.getByText('1234567')).toBeInTheDocument();
    expect(screen.getByText('v2')).toBeInTheDocument();
    expect(screen.getByText('#7 (0.1.0)')).toBeInTheDocument();
    expect(screen.getByText('Configured')).toBeInTheDocument();
    expect(screen.getByText('Not configured')).toBeInTheDocument();
    expect(screen.getByText('LIGHTSCRAPER_SCREENSCRAPER_DEV_ID')).toBeInTheDocument();
    expect(screen.getByText('LIGHTSCRAPER_SCREENSCRAPER_DEV_PASSWORD')).toBeInTheDocument();
    expect(screen.getByText(/never stored/)).toBeInTheDocument();
    expect(screen.getByText(/never moved or modified/)).toBeInTheDocument();
  });

  it('renders with no provider data yet', () => {
    render(
      <SettingsView
        info={null}
        ping={null}
        providers={[]}
        heartbeat={null}
        connection="connecting"
      />,
    );
    expect(screen.getByText('No providers registered.')).toBeInTheDocument();
    expect(screen.getByText('Waiting…')).toBeInTheDocument();
    expect(screen.getByText('Connecting')).toBeInTheDocument();
  });
});
