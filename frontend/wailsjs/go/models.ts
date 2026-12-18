export namespace app {
	
	export class AppInfo {
	    name: string;
	    version: string;
	    commit: string;
	    buildDate: string;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.commit = source["commit"];
	        this.buildDate = source["buildDate"];
	    }
	}
	export class PingResult {
	    status: string;
	    message: string;
	    database: string;
	    schemaVersion: number;
	    goVersion: string;
	
	    static createFrom(source: any = {}) {
	        return new PingResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.message = source["message"];
	        this.database = source["database"];
	        this.schemaVersion = source["schemaVersion"];
	        this.goVersion = source["goVersion"];
	    }
	}
	export class ROMListResult {
	    roms: store.ROM[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new ROMListResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.roms = this.convertValues(source["roms"], store.ROM);
	        this.total = source["total"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace health {
	
	export class Issue {
	    code: string;
	    severity: string;
	    systemId?: string;
	    romId?: number;
	    relativePath?: string;
	    path?: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.severity = source["severity"];
	        this.systemId = source["systemId"];
	        this.romId = source["romId"];
	        this.relativePath = source["relativePath"];
	        this.path = source["path"];
	        this.message = source["message"];
	    }
	}
	export class Report {
	    generatedAt: string;
	    systems: number;
	    roms: number;
	    totalIssues: number;
	    truncated: boolean;
	    counts: Record<string, number>;
	    issues: Issue[];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.generatedAt = source["generatedAt"];
	        this.systems = source["systems"];
	        this.roms = source["roms"];
	        this.totalIssues = source["totalIssues"];
	        this.truncated = source["truncated"];
	        this.counts = source["counts"];
	        this.issues = this.convertValues(source["issues"], Issue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace metadata {
	
	export class Candidate {
	    ProviderID: string;
	    GameID: string;
	    SystemID: string;
	    Title: string;
	    AltTitles: string[];
	    Regions: string[];
	    ReleaseDate: string;
	    Developer: string;
	    Publisher: string;
	    Genre: string;
	    Players: string;
	    Rating: string;
	    Description: string;
	    Media: Record<string, string>;
	    MatchScore: number;
	    MatchedTitle: string;
	    MatchedByAlias: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Candidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ProviderID = source["ProviderID"];
	        this.GameID = source["GameID"];
	        this.SystemID = source["SystemID"];
	        this.Title = source["Title"];
	        this.AltTitles = source["AltTitles"];
	        this.Regions = source["Regions"];
	        this.ReleaseDate = source["ReleaseDate"];
	        this.Developer = source["Developer"];
	        this.Publisher = source["Publisher"];
	        this.Genre = source["Genre"];
	        this.Players = source["Players"];
	        this.Rating = source["Rating"];
	        this.Description = source["Description"];
	        this.Media = source["Media"];
	        this.MatchScore = source["MatchScore"];
	        this.MatchedTitle = source["MatchedTitle"];
	        this.MatchedByAlias = source["MatchedByAlias"];
	    }
	}
	export class Metadata {
	    ProviderID: string;
	    ProviderGameID: string;
	    Name: string;
	    SortName: string;
	    Description: string;
	    Rating: string;
	    ReleaseDate: string;
	    Developer: string;
	    Publisher: string;
	    Genre: string;
	    Players: string;
	    Family: string;
	    Region: string;
	    Tags: string;
	    Language: string;
	    Emulator: string;
	    Core: string;
	    Media: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Metadata(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ProviderID = source["ProviderID"];
	        this.ProviderGameID = source["ProviderGameID"];
	        this.Name = source["Name"];
	        this.SortName = source["SortName"];
	        this.Description = source["Description"];
	        this.Rating = source["Rating"];
	        this.ReleaseDate = source["ReleaseDate"];
	        this.Developer = source["Developer"];
	        this.Publisher = source["Publisher"];
	        this.Genre = source["Genre"];
	        this.Players = source["Players"];
	        this.Family = source["Family"];
	        this.Region = source["Region"];
	        this.Tags = source["Tags"];
	        this.Language = source["Language"];
	        this.Emulator = source["Emulator"];
	        this.Core = source["Core"];
	        this.Media = source["Media"];
	    }
	}
	export class ScoredCandidate {
	    Candidate: Candidate;
	    Score: number;
	
	    static createFrom(source: any = {}) {
	        return new ScoredCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Candidate = this.convertValues(source["Candidate"], Candidate);
	        this.Score = source["Score"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace provider {
	
	export class Info {
	    id: string;
	    name: string;
	    configured: boolean;
	    requiresCredentials: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Info(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.configured = source["configured"];
	        this.requiresCredentials = source["requiresCredentials"];
	        this.message = source["message"];
	    }
	}

}

export namespace scanner {
	
	export class ScanIssue {
	    SystemID: string;
	    Path: string;
	    Phase: string;
	    Kind: string;
	    Message: string;
	
	    static createFrom(source: any = {}) {
	        return new ScanIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.SystemID = source["SystemID"];
	        this.Path = source["Path"];
	        this.Phase = source["Phase"];
	        this.Kind = source["Kind"];
	        this.Message = source["Message"];
	    }
	}

}

export namespace service {
	
	export class ApplyOptions {
	    systemId?: string;
	    overwriteFields?: string[];
	    overwriteMedia?: boolean;
	    disableCreateMissing?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ApplyOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.systemId = source["systemId"];
	        this.overwriteFields = source["overwriteFields"];
	        this.overwriteMedia = source["overwriteMedia"];
	        this.disableCreateMissing = source["disableCreateMissing"];
	    }
	}
	export class ApplySummary {
	    systemsProcessed: number;
	    systemsFailed: number;
	    entriesAdded: number;
	    fieldsAdded: number;
	    fieldsReplaced: number;
	    fieldsSkipped: number;
	    mediaCopied: number;
	    issues?: string[];
	    backups?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ApplySummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.systemsProcessed = source["systemsProcessed"];
	        this.systemsFailed = source["systemsFailed"];
	        this.entriesAdded = source["entriesAdded"];
	        this.fieldsAdded = source["fieldsAdded"];
	        this.fieldsReplaced = source["fieldsReplaced"];
	        this.fieldsSkipped = source["fieldsSkipped"];
	        this.mediaCopied = source["mediaCopied"];
	        this.issues = source["issues"];
	        this.backups = source["backups"];
	    }
	}
	export class ROMDetail {
	    rom: store.ROM;
	    mediaAssets: store.MediaAsset[];
	    existing?: Record<string, string>;
	    inGamelist: boolean;
	    gamelistNote?: string;
	
	    static createFrom(source: any = {}) {
	        return new ROMDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rom = this.convertValues(source["rom"], store.ROM);
	        this.mediaAssets = this.convertValues(source["mediaAssets"], store.MediaAsset);
	        this.existing = source["existing"];
	        this.inGamelist = source["inGamelist"];
	        this.gamelistNote = source["gamelistNote"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScrapeOptions {
	    systemId?: string;
	    skipMatched?: boolean;
	    providerId?: string;
	    downloadMedia?: boolean;
	    maxImageDimension?: number;
	    romIds?: number[];
	
	    static createFrom(source: any = {}) {
	        return new ScrapeOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.systemId = source["systemId"];
	        this.skipMatched = source["skipMatched"];
	        this.providerId = source["providerId"];
	        this.downloadMedia = source["downloadMedia"];
	        this.maxImageDimension = source["maxImageDimension"];
	        this.romIds = source["romIds"];
	    }
	}
	export class State {
	    romRoot: string;
	    systems: store.System[];
	    providers: provider.Info[];
	    latestTasks: tasks.Task[];
	    scanIssues?: scanner.ScanIssue[];
	    scanSummary?: store.ScanSummary;
	    applySummary?: ApplySummary;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.romRoot = source["romRoot"];
	        this.systems = this.convertValues(source["systems"], store.System);
	        this.providers = this.convertValues(source["providers"], provider.Info);
	        this.latestTasks = this.convertValues(source["latestTasks"], tasks.Task);
	        this.scanIssues = this.convertValues(source["scanIssues"], scanner.ScanIssue);
	        this.scanSummary = this.convertValues(source["scanSummary"], store.ScanSummary);
	        this.applySummary = this.convertValues(source["applySummary"], ApplySummary);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace store {
	
	export class ApplyLogEntry {
	    id: number;
	    systemId: string;
	    romId: number;
	    relativePath: string;
	    field: string;
	    action: string;
	    oldValue?: string;
	    newValue?: string;
	    backupPath?: string;
	    appliedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new ApplyLogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.systemId = source["systemId"];
	        this.romId = source["romId"];
	        this.relativePath = source["relativePath"];
	        this.field = source["field"];
	        this.action = source["action"];
	        this.oldValue = source["oldValue"];
	        this.newValue = source["newValue"];
	        this.backupPath = source["backupPath"];
	        this.appliedAt = source["appliedAt"];
	    }
	}
	export class MediaAsset {
	    id: number;
	    romId: number;
	    mediaType: string;
	    sourceUrl: string;
	    cachePath: string;
	    sha256: string;
	    contentType: string;
	    sizeBytes: number;
	    width: number;
	    height: number;
	    state: string;
	    error?: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new MediaAsset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.romId = source["romId"];
	        this.mediaType = source["mediaType"];
	        this.sourceUrl = source["sourceUrl"];
	        this.cachePath = source["cachePath"];
	        this.sha256 = source["sha256"];
	        this.contentType = source["contentType"];
	        this.sizeBytes = source["sizeBytes"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.state = source["state"];
	        this.error = source["error"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class ROM {
	    id: number;
	    systemId: string;
	    relativePath: string;
	    name: string;
	    extension: string;
	    sizeBytes: number;
	    modTime: string;
	    displayName: string;
	    present: boolean;
	    crc32?: string;
	    md5?: string;
	    metadata?: metadata.Metadata;
	    matchStatus: string;
	    matchScore: number;
	    matchReason?: string;
	    providerId?: string;
	    providerGameId?: string;
	    candidates?: metadata.ScoredCandidate[];
	    scrapedAt?: string;
	    lastError?: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new ROM(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.systemId = source["systemId"];
	        this.relativePath = source["relativePath"];
	        this.name = source["name"];
	        this.extension = source["extension"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modTime = source["modTime"];
	        this.displayName = source["displayName"];
	        this.present = source["present"];
	        this.crc32 = source["crc32"];
	        this.md5 = source["md5"];
	        this.metadata = this.convertValues(source["metadata"], metadata.Metadata);
	        this.matchStatus = source["matchStatus"];
	        this.matchScore = source["matchScore"];
	        this.matchReason = source["matchReason"];
	        this.providerId = source["providerId"];
	        this.providerGameId = source["providerGameId"];
	        this.candidates = this.convertValues(source["candidates"], metadata.ScoredCandidate);
	        this.scrapedAt = source["scrapedAt"];
	        this.lastError = source["lastError"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ROMFilter {
	    systemId: string;
	    search: string;
	    matchStatus: string;
	    includeMissing: boolean;
	    limit: number;
	    offset: number;
	
	    static createFrom(source: any = {}) {
	        return new ROMFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.systemId = source["systemId"];
	        this.search = source["search"];
	        this.matchStatus = source["matchStatus"];
	        this.includeMissing = source["includeMissing"];
	        this.limit = source["limit"];
	        this.offset = source["offset"];
	    }
	}
	export class ScanSummary {
	    systems: number;
	    roms: number;
	    missingSystems: number;
	    missingRoms: number;
	
	    static createFrom(source: any = {}) {
	        return new ScanSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.systems = source["systems"];
	        this.roms = source["roms"];
	        this.missingSystems = source["missingSystems"];
	        this.missingRoms = source["missingRoms"];
	    }
	}
	export class System {
	    id: string;
	    path: string;
	    extensions: string[];
	    romCount: number;
	    present: boolean;
	    scannedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new System(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.extensions = source["extensions"];
	        this.romCount = source["romCount"];
	        this.present = source["present"];
	        this.scannedAt = source["scannedAt"];
	    }
	}

}

export namespace tasks {
	
	export class Task {
	    id: number;
	    type: string;
	    state: string;
	    progressDone: number;
	    progressTotal: number;
	    message?: string;
	    error?: string;
	    createdAt: string;
	    startedAt?: string;
	    finishedAt?: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Task(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.state = source["state"];
	        this.progressDone = source["progressDone"];
	        this.progressTotal = source["progressTotal"];
	        this.message = source["message"];
	        this.error = source["error"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}

}

