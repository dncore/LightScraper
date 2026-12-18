import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  api,
  type ApplySummary,
  type ROM,
  type ROMDetail,
  type State,
  type Task,
} from '../lib/api';
import {
  describeError,
  errorSummary,
  formatBytes,
  formatTimestamp,
  isActiveTask,
  matchStatusLabel,
  matchStatusTone,
  mediaLabel,
  OVERWRITE_FIELDS,
  percent,
} from '../lib/format';

interface LibraryViewProps {
  state: State;
  activeTask: Task | null;
  refreshKey: number;
  onStateChanged: () => void | Promise<void>;
  onTaskStarted: (task: Task) => void;
}

const PAGE_SIZE = 50;

export default function LibraryView({
  state,
  activeTask,
  refreshKey,
  onStateChanged,
  onTaskStarted,
}: LibraryViewProps) {
  const [rootDraft, setRootDraft] = useState(state.romRoot ?? '');
  const [selectedSystem, setSelectedSystem] = useState<string>('');
  const [search, setSearch] = useState('');
  const [matchFilter, setMatchFilter] = useState('');
  const [offset, setOffset] = useState(0);
  const [roms, setRoms] = useState<ROM[]>([]);
  const [total, setTotal] = useState(0);
  const [romsLoading, setRomsLoading] = useState(false);
  const [romsError, setRomsError] = useState<string | null>(null);

  const [selectedRomId, setSelectedRomId] = useState<number | null>(null);
  const [detail, setDetail] = useState<ROMDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);

  const [providerId, setProviderId] = useState('');
  const [skipMatched, setSkipMatched] = useState(true);
  const [downloadMedia, setDownloadMedia] = useState(true);
  const [maxDimension, setMaxDimension] = useState('0');

  const [applyMode, setApplyMode] = useState<'fill' | 'selected'>('fill');
  const [overwriteFields, setOverwriteFields] = useState<string[]>(['name']);
  const [overwriteMedia, setOverwriteMedia] = useState(false);
  const [createMissing, setCreateMissing] = useState(true);

  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const detailRequest = useRef(0);

  const configuredProviders = useMemo(
    () => state.providers.filter((provider) => provider.configured),
    [state.providers],
  );

  useEffect(() => {
    setRootDraft(state.romRoot ?? '');
  }, [state.romRoot]);

  useEffect(() => {
    if (configuredProviders.length === 0) {
      setProviderId('');
      return;
    }
    setProviderId((current) =>
      configuredProviders.some((provider) => provider.id === current)
        ? current
        : configuredProviders[0].id,
    );
  }, [configuredProviders]);

  useEffect(() => {
    if (state.systems.length === 0) {
      setSelectedSystem('');
      return;
    }
    setSelectedSystem((current) =>
      state.systems.some((system) => system.id === current) ? current : state.systems[0].id,
    );
  }, [state.systems]);

  useEffect(() => {
    setOffset(0);
  }, [selectedSystem, search, matchFilter]);

  useEffect(() => {
    if (!selectedSystem) {
      setRoms([]);
      setTotal(0);
      return;
    }
    let cancelled = false;
    setRomsLoading(true);
    setRomsError(null);
    api
      .listROMs({
        systemId: selectedSystem,
        search,
        matchStatus: matchFilter,
        includeMissing: false,
        limit: PAGE_SIZE,
        offset,
      })
      .then((result) => {
        if (cancelled) {
          return;
        }
        setRoms(result.roms ?? []);
        setTotal(result.total ?? 0);
      })
      .catch((cause) => {
        if (!cancelled) {
          setRomsError(describeError(cause));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setRomsLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [selectedSystem, search, matchFilter, offset, refreshKey]);

  useEffect(() => {
    if (selectedRomId === null) {
      setDetail(null);
      return;
    }
    const requestId = ++detailRequest.current;
    setDetailLoading(true);
    setDetailError(null);
    api
      .getROMDetail(selectedRomId)
      .then((next) => {
        if (detailRequest.current === requestId) {
          setDetail(next);
        }
      })
      .catch((cause) => {
        if (detailRequest.current === requestId) {
          setDetailError(describeError(cause));
        }
      })
      .finally(() => {
        if (detailRequest.current === requestId) {
          setDetailLoading(false);
        }
      });
  }, [selectedRomId, refreshKey]);

  const busy = Boolean(activeTask && isActiveTask(activeTask.state));

  const handleBrowse = useCallback(async () => {
    setActionError(null);
    try {
      const chosen = await api.chooseROMRoot();
      if (chosen) {
        setRootDraft(chosen);
      }
    } catch (cause) {
      setActionError(describeError(cause));
    }
  }, []);

  const handleScan = useCallback(async () => {
    setActionError(null);
    setNotice(null);
    if (!rootDraft.trim()) {
      setActionError('Enter or choose a ROM library root directory first.');
      return;
    }
    try {
      const task = await api.startScan(rootDraft.trim());
      onTaskStarted(task);
      setNotice('Library scan queued.');
      await onStateChanged();
    } catch (cause) {
      setActionError(describeError(cause));
    }
  }, [rootDraft, onStateChanged, onTaskStarted]);

  const handleScrape = useCallback(async () => {
    setActionError(null);
    setNotice(null);
    if (!providerId) {
      setActionError(
        'No metadata provider is configured. See Settings for the required environment variables.',
      );
      return;
    }
    const dimension = Number.parseInt(maxDimension, 10);
    if (Number.isNaN(dimension) || dimension < 0 || dimension > 8192) {
      setActionError('Max image dimension must be a number between 0 and 8192.');
      return;
    }
    try {
      const task = await api.startScrape({
        systemId: selectedSystem,
        providerId,
        skipMatched,
        downloadMedia,
        maxImageDimension: dimension,
      });
      onTaskStarted(task);
      setNotice('Metadata scrape queued.');
    } catch (cause) {
      setActionError(describeError(cause));
    }
  }, [providerId, selectedSystem, skipMatched, downloadMedia, maxDimension, onTaskStarted]);

  const handleApply = useCallback(async () => {
    setActionError(null);
    setNotice(null);
    try {
      const task = await api.startApply({
        systemId: selectedSystem,
        overwriteFields: applyMode === 'selected' ? overwriteFields : [],
        overwriteMedia,
        disableCreateMissing: !createMissing,
      });
      onTaskStarted(task);
      setNotice('Gamelist update queued.');
    } catch (cause) {
      setActionError(describeError(cause));
    }
  }, [selectedSystem, applyMode, overwriteFields, overwriteMedia, createMissing, onTaskStarted]);

  const toggleField = (field: string) => {
    setOverwriteFields((current) =>
      current.includes(field) ? current.filter((item) => item !== field) : [...current, field],
    );
  };

  const page = Math.floor(offset / PAGE_SIZE) + 1;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const applySummary = state.applySummary;
  const applyWarning = errorSummary(applySummary);

  return (
    <div className="view library-view">
      <section className="panel" aria-labelledby="library-root-heading">
        <div className="panel-heading">
          <div>
            <p className="eyebrow">Step 1</p>
            <h2 id="library-root-heading">ROM library root</h2>
          </div>
          {state.scanSummary ? (
            <span className="muted small">
              Last scan: {state.scanSummary.systems} systems · {state.scanSummary.roms} ROMs
              {state.scanSummary.missingRoms > 0
                ? ` · ${state.scanSummary.missingRoms} missing`
                : ''}
            </span>
          ) : null}
        </div>
        <div className="field-row">
          <label className="sr-only" htmlFor="rom-root">
            ROM root directory
          </label>
          <input
            id="rom-root"
            className="text-input grow"
            value={rootDraft}
            placeholder="/path/to/batocera/roms"
            onChange={(event) => setRootDraft(event.target.value)}
            spellCheck={false}
          />
          <button className="button secondary" type="button" onClick={() => void handleBrowse()}>
            Browse…
          </button>
          <button
            className="button primary"
            type="button"
            onClick={() => void handleScan()}
            disabled={busy}
          >
            Scan library
          </button>
        </div>
        <p className="hint">
          Scanning is read-only. ROM files are never moved, renamed, or modified.
        </p>
        {state.scanIssues && state.scanIssues.length > 0 ? (
          <details className="inline-details">
            <summary>{state.scanIssues.length} scan notes</summary>
            <ul className="compact-list">
              {state.scanIssues.slice(0, 20).map((issue, index) => (
                <li key={`${issue.Kind}-${issue.Path}-${index}`}>
                  <strong>{issue.Kind}</strong> · {issue.SystemID || 'root'} · {issue.Message}
                </li>
              ))}
            </ul>
          </details>
        ) : null}
      </section>

      {actionError ? (
        <div className="alert error" role="alert">
          {actionError}
        </div>
      ) : null}
      {notice ? (
        <div className="alert info" role="status">
          {notice}
        </div>
      ) : null}

      {state.systems.length === 0 ? (
        <section className="panel empty-state">
          <h3>No systems scanned yet</h3>
          <p>
            Choose a Batocera or EmulationStation <code>roms</code> directory and run a scan to
            build your local library index.
          </p>
        </section>
      ) : (
        <div className="library-grid">
          <aside className="panel systems-panel" aria-labelledby="systems-heading">
            <h3 id="systems-heading">Systems</h3>
            <ul className="system-list">
              {state.systems.map((system) => (
                <li key={system.id}>
                  <button
                    type="button"
                    className={`system-button ${selectedSystem === system.id ? 'active' : ''}`}
                    onClick={() => {
                      setSelectedSystem(system.id);
                      setSelectedRomId(null);
                    }}
                  >
                    <span className="system-name">{system.id}</span>
                    <span className="badge">{system.romCount}</span>
                  </button>
                </li>
              ))}
            </ul>
          </aside>

          <section className="panel roms-panel" aria-labelledby="roms-heading">
            <div className="panel-heading">
              <div>
                <p className="eyebrow">Library</p>
                <h3 id="roms-heading">{selectedSystem || 'ROMs'}</h3>
              </div>
              <span className="muted small">{total} matching ROMs</span>
            </div>
            <div className="filter-row">
              <label className="sr-only" htmlFor="rom-search">
                Search ROMs
              </label>
              <input
                id="rom-search"
                className="text-input grow"
                type="search"
                placeholder="Filter by title or path"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
              <label className="sr-only" htmlFor="match-filter">
                Match status filter
              </label>
              <select
                id="match-filter"
                className="select-input"
                value={matchFilter}
                onChange={(event) => setMatchFilter(event.target.value)}
              >
                <option value="">All statuses</option>
                <option value="unscraped">Unscraped</option>
                <option value="auto">Matched</option>
                <option value="manual">Manual match</option>
                <option value="ambiguous">Needs review</option>
                <option value="none">No match</option>
                <option value="rejected">Rejected</option>
              </select>
            </div>
            {romsError ? (
              <div className="alert error" role="alert">
                {romsError}
              </div>
            ) : null}
            {romsLoading ? (
              <p className="muted">Loading ROMs…</p>
            ) : roms.length === 0 ? (
              <p className="muted empty-inline">No ROMs match these filters.</p>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Size</th>
                      <th>Match</th>
                      <th>Score</th>
                    </tr>
                  </thead>
                  <tbody>
                    {roms.map((rom) => (
                      <tr
                        key={rom.id}
                        className={selectedRomId === rom.id ? 'selected' : undefined}
                      >
                        <td>
                          <button
                            type="button"
                            className="link-button rom-name-button"
                            onClick={() => setSelectedRomId(rom.id)}
                          >
                            {rom.displayName || rom.name}
                          </button>
                          <div className="muted tiny">{rom.relativePath}</div>
                        </td>
                        <td>{formatBytes(rom.sizeBytes)}</td>
                        <td>
                          <span className={`status-pill tone-${matchStatusTone(rom.matchStatus)}`}>
                            {matchStatusLabel(rom.matchStatus)}
                          </span>
                        </td>
                        <td>{rom.matchScore > 0 ? percent(rom.matchScore) : '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <div className="pagination">
              <button
                type="button"
                className="button secondary small"
                disabled={offset === 0 || romsLoading}
                onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
              >
                Previous
              </button>
              <span className="muted small">
                Page {page} of {pageCount}
              </span>
              <button
                type="button"
                className="button secondary small"
                disabled={offset + PAGE_SIZE >= total || romsLoading}
                onClick={() => setOffset(offset + PAGE_SIZE)}
              >
                Next
              </button>
            </div>
          </section>

          <aside className="panel detail-panel" aria-labelledby="rom-detail-heading">
            <h3 id="rom-detail-heading">ROM detail</h3>
            {selectedRomId === null ? (
              <p className="muted small">
                Select a ROM to inspect its metadata and gamelist state.
              </p>
            ) : detailLoading && !detail ? (
              <p className="muted small">Loading detail…</p>
            ) : detailError ? (
              <div className="alert error" role="alert">
                {detailError}
              </div>
            ) : detail ? (
              <div className="detail-body">
                <div>
                  <p className="detail-title">{detail.rom.displayName || detail.rom.name}</p>
                  <p className="muted tiny">{detail.rom.relativePath}</p>
                </div>
                <dl className="kv">
                  <div>
                    <dt>Status</dt>
                    <dd>
                      <span
                        className={`status-pill tone-${matchStatusTone(detail.rom.matchStatus)}`}
                      >
                        {matchStatusLabel(detail.rom.matchStatus)}
                      </span>
                    </dd>
                  </div>
                  <div>
                    <dt>Size</dt>
                    <dd>{formatBytes(detail.rom.sizeBytes)}</dd>
                  </div>
                  <div>
                    <dt>Gamelist</dt>
                    <dd>
                      {detail.inGamelist ? 'Entry present' : detail.gamelistNote || 'Not listed'}
                    </dd>
                  </div>
                  {detail.rom.lastError ? (
                    <div>
                      <dt>Last error</dt>
                      <dd className="text-danger">{detail.rom.lastError}</dd>
                    </div>
                  ) : null}
                </dl>
                {detail.rom.metadata ? (
                  <div className="detail-section">
                    <h4>Matched metadata</h4>
                    <dl className="kv">
                      <div>
                        <dt>Title</dt>
                        <dd>{detail.rom.metadata.Name || '—'}</dd>
                      </div>
                      <div>
                        <dt>Developer</dt>
                        <dd>{detail.rom.metadata.Developer || '—'}</dd>
                      </div>
                      <div>
                        <dt>Publisher</dt>
                        <dd>{detail.rom.metadata.Publisher || '—'}</dd>
                      </div>
                      <div>
                        <dt>Released</dt>
                        <dd>{detail.rom.metadata.ReleaseDate || '—'}</dd>
                      </div>
                      <div>
                        <dt>Genre</dt>
                        <dd>{detail.rom.metadata.Genre || '—'}</dd>
                      </div>
                    </dl>
                  </div>
                ) : null}
                {detail.mediaAssets.length > 0 ? (
                  <div className="detail-section">
                    <h4>Media</h4>
                    <ul className="compact-list">
                      {detail.mediaAssets.map((asset) => (
                        <li key={asset.id}>
                          <strong>{mediaLabel(asset.mediaType)}</strong> · {asset.state}
                          {asset.error ? ` · ${asset.error}` : ''}
                        </li>
                      ))}
                    </ul>
                  </div>
                ) : null}
                {detail.existing && Object.keys(detail.existing).length > 0 ? (
                  <div className="detail-section">
                    <h4>Existing gamelist fields</h4>
                    <dl className="kv">
                      {Object.entries(detail.existing)
                        .slice(0, 8)
                        .map(([key, value]) => (
                          <div key={key}>
                            <dt>{key}</dt>
                            <dd>{value}</dd>
                          </div>
                        ))}
                    </dl>
                  </div>
                ) : null}
              </div>
            ) : null}
          </aside>
        </div>
      )}

      <div className="grid-2">
        <section className="panel" aria-labelledby="scrape-heading">
          <div className="panel-heading">
            <div>
              <p className="eyebrow">Step 2</p>
              <h3 id="scrape-heading">Scrape metadata</h3>
            </div>
          </div>
          {configuredProviders.length === 0 ? (
            <div className="alert warn">
              No provider is configured. Set the ScreenScraper environment variables described in
              Settings, then restart LightScraper. Credentials stay in the environment and are never
              stored or logged.
            </div>
          ) : null}
          <div className="form-grid">
            <label>
              <span>Provider</span>
              <select
                className="select-input"
                value={providerId}
                onChange={(event) => setProviderId(event.target.value)}
                disabled={configuredProviders.length === 0}
              >
                {configuredProviders.length === 0 ? <option value="">Not configured</option> : null}
                {configuredProviders.map((provider) => (
                  <option key={provider.id} value={provider.id}>
                    {provider.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <span>Max image dimension (px, 0 = original)</span>
              <input
                className="text-input"
                type="number"
                min={0}
                max={8192}
                value={maxDimension}
                onChange={(event) => setMaxDimension(event.target.value)}
              />
            </label>
          </div>
          <div className="checkbox-row">
            <label className="checkbox">
              <input
                type="checkbox"
                checked={skipMatched}
                onChange={(event) => setSkipMatched(event.target.checked)}
              />
              Skip already matched ROMs
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={downloadMedia}
                onChange={(event) => setDownloadMedia(event.target.checked)}
              />
              Download media to local cache
            </label>
          </div>
          <div className="actions-row">
            <button
              type="button"
              className="button primary"
              onClick={() => void handleScrape()}
              disabled={busy || !providerId}
            >
              Scrape {selectedSystem || 'library'}
            </button>
          </div>
        </section>

        <section className="panel" aria-labelledby="apply-heading">
          <div className="panel-heading">
            <div>
              <p className="eyebrow">Step 3</p>
              <h3 id="apply-heading">Apply to gamelist.xml</h3>
            </div>
          </div>
          <fieldset className="radio-group">
            <legend>Overwrite policy</legend>
            <label className="checkbox">
              <input
                type="radio"
                name="apply-mode"
                checked={applyMode === 'fill'}
                onChange={() => setApplyMode('fill')}
              />
              Fill empty fields only (safe default)
            </label>
            <label className="checkbox">
              <input
                type="radio"
                name="apply-mode"
                checked={applyMode === 'selected'}
                onChange={() => setApplyMode('selected')}
              />
              Also overwrite selected fields
            </label>
          </fieldset>
          {applyMode === 'selected' ? (
            <div className="chip-grid" role="group" aria-label="Fields to overwrite">
              {OVERWRITE_FIELDS.map((field) => (
                <label
                  key={field}
                  className={`chip ${overwriteFields.includes(field) ? 'checked' : ''}`}
                >
                  <input
                    type="checkbox"
                    checked={overwriteFields.includes(field)}
                    onChange={() => toggleField(field)}
                  />
                  {field}
                </label>
              ))}
            </div>
          ) : null}
          <div className="checkbox-row">
            <label className="checkbox">
              <input
                type="checkbox"
                checked={overwriteMedia}
                onChange={(event) => setOverwriteMedia(event.target.checked)}
              />
              Overwrite differing media files
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={createMissing}
                onChange={(event) => setCreateMissing(event.target.checked)}
              />
              Create gamelist.xml if missing
            </label>
          </div>
          <div className="actions-row">
            <button
              type="button"
              className="button primary"
              onClick={() => void handleApply()}
              disabled={busy}
            >
              Apply to gamelist
            </button>
          </div>
          <p className="hint">
            Existing values and unknown XML content are preserved. A backup is created before an
            existing gamelist.xml is replaced.
          </p>
          {applySummary ? (
            <div className="summary-box">
              <h4>Last apply summary</h4>
              <div className="stat-strip">
                <span>
                  <strong>{applySummary.systemsProcessed}</strong> systems
                </span>
                <span>
                  <strong>{applySummary.entriesAdded}</strong> entries
                </span>
                <span>
                  <strong>{applySummary.fieldsAdded}</strong> fields added
                </span>
                <span>
                  <strong>{applySummary.fieldsReplaced}</strong> replaced
                </span>
                <span>
                  <strong>{applySummary.mediaCopied}</strong> media copied
                </span>
              </div>
              {applySummary.backups && applySummary.backups.length > 0 ? (
                <p className="muted tiny">
                  Backups:{' '}
                  {applySummary.backups.map((backup) => backup.split(/[\\/]/).pop()).join(', ')}
                </p>
              ) : null}
              {applyWarning ? <p className="text-danger tiny">{applyWarning}</p> : null}
            </div>
          ) : null}
        </section>
      </div>
    </div>
  );
}
