import type { AppInfo, PingResult, ProviderInfo } from '../lib/api';

interface SettingsViewProps {
  info: AppInfo | null;
  ping: PingResult | null;
  providers: ProviderInfo[];
  heartbeat: { sequence: number; version: string } | null;
  connection: 'connecting' | 'connected' | 'error';
}

const SCREENSCRAPER_ENV = [
  'LIGHTSCRAPER_SCREENSCRAPER_DEV_ID',
  'LIGHTSCRAPER_SCREENSCRAPER_DEV_PASSWORD',
  'LIGHTSCRAPER_SCREENSCRAPER_SOFTNAME',
  'LIGHTSCRAPER_SCREENSCRAPER_USER',
  'LIGHTSCRAPER_SCREENSCRAPER_PASSWORD',
];

export default function SettingsView({
  info,
  ping,
  providers,
  heartbeat,
  connection,
}: SettingsViewProps) {
  return (
    <div className="view settings-view">
      <section className="panel">
        <p className="eyebrow">About</p>
        <h2>LightScraper</h2>
        <dl className="kv">
          <div>
            <dt>Version</dt>
            <dd>{info?.version ?? '0.1.0-dev'}</dd>
          </div>
          <div>
            <dt>Commit</dt>
            <dd>{info?.commit && info.commit !== 'unknown' ? info.commit.slice(0, 7) : 'local'}</dd>
          </div>
          <div>
            <dt>Backend</dt>
            <dd>
              {connection === 'connected'
                ? 'Connected'
                : connection === 'error'
                  ? 'Unavailable'
                  : 'Connecting'}
            </dd>
          </div>
          <div>
            <dt>Schema</dt>
            <dd>{ping ? `v${ping.schemaVersion}` : '—'}</dd>
          </div>
          <div>
            <dt>Go runtime</dt>
            <dd>{ping?.goVersion ?? '—'}</dd>
          </div>
          <div>
            <dt>Heartbeat</dt>
            <dd>{heartbeat ? `#${heartbeat.sequence} (${heartbeat.version})` : 'Waiting…'}</dd>
          </div>
        </dl>
      </section>

      <section className="panel">
        <p className="eyebrow">Providers</p>
        <h2>Metadata sources</h2>
        {providers.length === 0 ? (
          <p className="muted">No providers registered.</p>
        ) : (
          <ul className="provider-list">
            {providers.map((providerInfo) => (
              <li key={providerInfo.id} className="provider-card">
                <div className="provider-head">
                  <div>
                    <strong>{providerInfo.name}</strong>
                    <span className="muted tiny"> · {providerInfo.id}</span>
                  </div>
                  <span className={`status-pill tone-${providerInfo.configured ? 'ok' : 'muted'}`}>
                    {providerInfo.configured ? 'Configured' : 'Not configured'}
                  </span>
                </div>
                <p className="muted small">{providerInfo.message}</p>
                {providerInfo.requiresCredentials ? (
                  <div className="env-box">
                    <p className="tiny muted">
                      Credentials are read from the environment at startup. They are never stored in
                      the database, written to logs, or shown in this window.
                    </p>
                    <ul className="compact-list mono tiny">
                      {SCREENSCRAPER_ENV.map((name) => (
                        <li key={name}>{name}</li>
                      ))}
                    </ul>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="panel">
        <p className="eyebrow">Privacy</p>
        <h2>Local-first and secret-safe</h2>
        <ul className="plain-list">
          <li>ROM files are opened read-only for scanning; they are never moved or modified.</li>
          <li>Provider credentials stay in environment variables and are redacted from errors.</li>
          <li>
            Media downloads only allow public HTTP(S) destinations and never follow local paths.
          </li>
          <li>
            Existing gamelist.xml values and unknown XML nodes are preserved; backups are kept.
          </li>
        </ul>
      </section>
    </div>
  );
}
