export namespace app {
	
	export class ExtractInboxOptions {
	    inbox_folder: string;
	    library_folder: string;
	    dry_run: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ExtractInboxOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.inbox_folder = source["inbox_folder"];
	        this.library_folder = source["library_folder"];
	        this.dry_run = source["dry_run"];
	    }
	}
	export class GameDLCDetail {
	    titleId: string;
	    name: string;
	    attributes: db.TitleAttributes;
	    status: string;
	    update_status: string;
	    local_version: number;
	    has_local_version: boolean;
	    available_version: number;
	    has_available_version: boolean;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new GameDLCDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.titleId = source["titleId"];
	        this.name = source["name"];
	        this.attributes = this.convertValues(source["attributes"], db.TitleAttributes);
	        this.status = source["status"];
	        this.update_status = source["update_status"];
	        this.local_version = source["local_version"];
	        this.has_local_version = source["has_local_version"];
	        this.available_version = source["available_version"];
	        this.has_available_version = source["has_available_version"];
	        this.path = source["path"];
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
	export class GameUpdateDetail {
	    version: number;
	    date: string;
	    status: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new GameUpdateDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.date = source["date"];
	        this.status = source["status"];
	        this.path = source["path"];
	    }
	}
	export class GameDetails {
	    attributes: db.TitleAttributes;
	    titleId: string;
	    name: string;
	    automatic_name: string;
	    custom_name: string;
	    release_date_text: string;
	    remote_available: boolean;
	    metadata_available: boolean;
	    base_collected: boolean;
	    base_path: string;
	    updates: GameUpdateDetail[];
	    local_only_updates: GameUpdateDetail[];
	    dlc: GameDLCDetail[];
	    local_only_dlc: GameDLCDetail[];
	
	    static createFrom(source: any = {}) {
	        return new GameDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attributes = this.convertValues(source["attributes"], db.TitleAttributes);
	        this.titleId = source["titleId"];
	        this.name = source["name"];
	        this.automatic_name = source["automatic_name"];
	        this.custom_name = source["custom_name"];
	        this.release_date_text = source["release_date_text"];
	        this.remote_available = source["remote_available"];
	        this.metadata_available = source["metadata_available"];
	        this.base_collected = source["base_collected"];
	        this.base_path = source["base_path"];
	        this.updates = this.convertValues(source["updates"], GameUpdateDetail);
	        this.local_only_updates = this.convertValues(source["local_only_updates"], GameUpdateDetail);
	        this.dlc = this.convertValues(source["dlc"], GameDLCDetail);
	        this.local_only_dlc = this.convertValues(source["local_only_dlc"], GameDLCDetail);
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
	export class Pair {
	    key: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new Pair(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	    }
	}
	export class LibraryTemplateData {
	    id: number;
	    name: string;
	    version: string;
	    dlc: string;
	    titleId: string;
	    path: string;
	    icon: string;
	    update: number;
	    region: string;
	    type: string;
	    update_id: string;
	    file_size: number;
	    release_date: string;
	    publisher: string;
	    genres: string[];
	    languages: string[];
	    players: number;
	    age_rating: number;
	    rating_content: string[];
	
	    static createFrom(source: any = {}) {
	        return new LibraryTemplateData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.dlc = source["dlc"];
	        this.titleId = source["titleId"];
	        this.path = source["path"];
	        this.icon = source["icon"];
	        this.update = source["update"];
	        this.region = source["region"];
	        this.type = source["type"];
	        this.update_id = source["update_id"];
	        this.file_size = source["file_size"];
	        this.release_date = source["release_date"];
	        this.publisher = source["publisher"];
	        this.genres = source["genres"];
	        this.languages = source["languages"];
	        this.players = source["players"];
	        this.age_rating = source["age_rating"];
	        this.rating_content = source["rating_content"];
	    }
	}
	export class LocalLibraryData {
	    library_data: LibraryTemplateData[];
	    issues: Pair[];
	    num_files: number;
	
	    static createFrom(source: any = {}) {
	        return new LocalLibraryData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.library_data = this.convertValues(source["library_data"], LibraryTemplateData);
	        this.issues = this.convertValues(source["issues"], Pair);
	        this.num_files = source["num_files"];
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
	export class GameNameOverrideResult {
	    title_name_overrides: Record<string, string>;
	    library: LocalLibraryData;
	    details: GameDetails;
	
	    static createFrom(source: any = {}) {
	        return new GameNameOverrideResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title_name_overrides = source["title_name_overrides"];
	        this.library = this.convertValues(source["library"], LocalLibraryData);
	        this.details = this.convertValues(source["details"], GameDetails);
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
	
	export class LibraryPipelineResult {
	    report?: library.Report;
	    library?: LocalLibraryData;
	
	    static createFrom(source: any = {}) {
	        return new LibraryPipelineResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.report = this.convertValues(source["report"], library.Report);
	        this.library = this.convertValues(source["library"], LocalLibraryData);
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
	export class LibraryPipelineRunOptions {
	    unpack: boolean;
	    merge: boolean;
	    cleanup: boolean;
	    trim: boolean;
	    keys_path: string;
	    output_folder: string;
	    selected_actions: string[];
	    inbox_run: boolean;
	    inbox_folder: string;
	    library_folder: string;
	    extract: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LibraryPipelineRunOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.unpack = source["unpack"];
	        this.merge = source["merge"];
	        this.cleanup = source["cleanup"];
	        this.trim = source["trim"];
	        this.keys_path = source["keys_path"];
	        this.output_folder = source["output_folder"];
	        this.selected_actions = source["selected_actions"];
	        this.inbox_run = source["inbox_run"];
	        this.inbox_folder = source["inbox_folder"];
	        this.library_folder = source["library_folder"];
	        this.extract = source["extract"];
	    }
	}
	
	
	export class OrganizationPreviewEntry {
	    kind: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new OrganizationPreviewEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	    }
	}
	export class OrganizationPreview {
	    root_folder: string;
	    entries: OrganizationPreviewEntry[];
	
	    static createFrom(source: any = {}) {
	        return new OrganizationPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root_folder = source["root_folder"];
	        this.entries = this.convertValues(source["entries"], OrganizationPreviewEntry);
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
	
	export class OrganizationResult {
	    status: string;
	    conflict_count: number;
	    library: LocalLibraryData;
	
	    static createFrom(source: any = {}) {
	        return new OrganizationResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.conflict_count = source["conflict_count"];
	        this.library = this.convertValues(source["library"], LocalLibraryData);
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
	
	export class SettingsSaveResult {
	    settings: settings.AppSettings;
	    restart_required: boolean;
	    restart_reasons: string[];
	    library?: LocalLibraryData;
	
	    static createFrom(source: any = {}) {
	        return new SettingsSaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.settings = this.convertValues(source["settings"], settings.AppSettings);
	        this.restart_required = source["restart_required"];
	        this.restart_reasons = source["restart_reasons"];
	        this.library = this.convertValues(source["library"], LocalLibraryData);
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
	export class SwitchTitle {
	    name: string;
	    titleId: string;
	    icon: string;
	    region: string;
	    release_date: string;
	    publisher: string;
	    genres: string[];
	    languages: string[];
	    players: number;
	    age_rating: number;
	    rating_content: string[];
	
	    static createFrom(source: any = {}) {
	        return new SwitchTitle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.titleId = source["titleId"];
	        this.icon = source["icon"];
	        this.region = source["region"];
	        this.release_date = source["release_date"];
	        this.publisher = source["publisher"];
	        this.genres = source["genres"];
	        this.languages = source["languages"];
	        this.players = source["players"];
	        this.age_rating = source["age_rating"];
	        this.rating_content = source["rating_content"];
	    }
	}

}

export namespace db {
	
	export class TitleAttributes {
	    id: string;
	    name?: string;
	    version?: string;
	    region?: string;
	    releaseDate?: number;
	    ParsedReleaseDate: string;
	    publisher?: string;
	    iconUrl?: string;
	    screenshots?: string[];
	    bannerUrl?: string;
	    description?: string;
	    size?: number;
	    isDemo?: boolean;
	    category?: string[];
	    languages?: string[];
	    numberOfPlayers?: number;
	    rating?: number;
	    ratingContent?: string[];
	
	    static createFrom(source: any = {}) {
	        return new TitleAttributes(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.region = source["region"];
	        this.releaseDate = source["releaseDate"];
	        this.ParsedReleaseDate = source["ParsedReleaseDate"];
	        this.publisher = source["publisher"];
	        this.iconUrl = source["iconUrl"];
	        this.screenshots = source["screenshots"];
	        this.bannerUrl = source["bannerUrl"];
	        this.description = source["description"];
	        this.size = source["size"];
	        this.isDemo = source["isDemo"];
	        this.category = source["category"];
	        this.languages = source["languages"];
	        this.numberOfPlayers = source["numberOfPlayers"];
	        this.rating = source["rating"];
	        this.ratingContent = source["ratingContent"];
	    }
	}

}

export namespace library {
	
	export class ActionReport {
	    id: number;
	    key: string;
	    kind: string;
	    sources: string[];
	    output?: string;
	    after?: number;
	    reason: string;
	    status: string;
	    blocked_reason?: string;
	    error?: string;
	    trash_dir?: string;
	    moved?: Record<string, string>;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ActionReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.sources = source["sources"];
	        this.output = source["output"];
	        this.after = source["after"];
	        this.reason = source["reason"];
	        this.status = source["status"];
	        this.blocked_reason = source["blocked_reason"];
	        this.error = source["error"];
	        this.trash_dir = source["trash_dir"];
	        this.moved = source["moved"];
	        this.bytes = source["bytes"];
	    }
	}
	export class ArchiveReport {
	    path: string;
	    status: string;
	    extracted?: string[];
	    trashed_to?: string;
	    trashed_volumes?: Record<string, string>;
	    error?: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new ArchiveReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.status = source["status"];
	        this.extracted = source["extracted"];
	        this.trashed_to = source["trashed_to"];
	        this.trashed_volumes = source["trashed_volumes"];
	        this.error = source["error"];
	        this.reason = source["reason"];
	    }
	}
	export class ExtractArchiveReport {
	    path: string;
	    volumes?: string[];
	    status: string;
	    reason?: string;
	    error?: string;
	    dest?: string;
	    files?: string[];
	    extracted?: string[];
	    kept?: string[];
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ExtractArchiveReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.volumes = source["volumes"];
	        this.status = source["status"];
	        this.reason = source["reason"];
	        this.error = source["error"];
	        this.dest = source["dest"];
	        this.files = source["files"];
	        this.extracted = source["extracted"];
	        this.kept = source["kept"];
	        this.bytes = source["bytes"];
	    }
	}
	export class ExtractSummary {
	    archives: number;
	    planned: number;
	    done: number;
	    skipped: number;
	    failed: number;
	    blocked: number;
	    files: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ExtractSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.archives = source["archives"];
	        this.planned = source["planned"];
	        this.done = source["done"];
	        this.skipped = source["skipped"];
	        this.failed = source["failed"];
	        this.blocked = source["blocked"];
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	    }
	}
	export class SpaceCheck {
	    dir: string;
	    needed: number;
	    free: number;
	    known: boolean;
	    ok: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SpaceCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.needed = source["needed"];
	        this.free = source["free"];
	        this.known = source["known"];
	        this.ok = source["ok"];
	    }
	}
	export class ExtractReport {
	    dry_run: boolean;
	    // Go type: time
	    started_at: any;
	    // Go type: time
	    finished_at: any;
	    folders: string[];
	    archives: ExtractArchiveReport[];
	    space: SpaceCheck[];
	    summary: ExtractSummary;
	    warnings: string[];
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new ExtractReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dry_run = source["dry_run"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.finished_at = this.convertValues(source["finished_at"], null);
	        this.folders = source["folders"];
	        this.archives = this.convertValues(source["archives"], ExtractArchiveReport);
	        this.space = this.convertValues(source["space"], SpaceCheck);
	        this.summary = this.convertValues(source["summary"], ExtractSummary);
	        this.warnings = source["warnings"];
	        this.errors = source["errors"];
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
	
	export class PeanutsBuild {
	    number: number;
	    display?: string;
	
	    static createFrom(source: any = {}) {
	        return new PeanutsBuild(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.display = source["display"];
	    }
	}
	export class PeanutsFlag {
	    kind: string;
	    title_id: string;
	    name: string;
	    have: number;
	    supported: PeanutsBuild[];
	    direction?: string;
	    companion: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PeanutsFlag(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.title_id = source["title_id"];
	        this.name = source["name"];
	        this.have = source["have"];
	        this.supported = this.convertValues(source["supported"], PeanutsBuild);
	        this.direction = source["direction"];
	        this.companion = source["companion"];
	        this.message = source["message"];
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
	export class PeanutsReport {
	    source: string;
	    app_version: string;
	    flags: PeanutsFlag[];
	    version_mismatches: number;
	    not_in_library: number;
	    note?: string;
	    supported_in_library?: string[];
	
	    static createFrom(source: any = {}) {
	        return new PeanutsReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.app_version = source["app_version"];
	        this.flags = this.convertValues(source["flags"], PeanutsFlag);
	        this.version_mismatches = source["version_mismatches"];
	        this.not_in_library = source["not_in_library"];
	        this.note = source["note"];
	        this.supported_in_library = source["supported_in_library"];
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
	export class Summary {
	    files: number;
	    nsps: number;
	    xcis: number;
	    games: number;
	    archives: number;
	    skipped: number;
	    excluded_in_trash: number;
	    from_file_name: number;
	    merges: number;
	    trims: number;
	    trashes: number;
	    planned: number;
	    blocked: number;
	    done: number;
	    failed: number;
	    skipped_actions: number;
	    bytes_to_write: number;
	    bytes_trimmed: number;
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.nsps = source["nsps"];
	        this.xcis = source["xcis"];
	        this.games = source["games"];
	        this.archives = source["archives"];
	        this.skipped = source["skipped"];
	        this.excluded_in_trash = source["excluded_in_trash"];
	        this.from_file_name = source["from_file_name"];
	        this.merges = source["merges"];
	        this.trims = source["trims"];
	        this.trashes = source["trashes"];
	        this.planned = source["planned"];
	        this.blocked = source["blocked"];
	        this.done = source["done"];
	        this.failed = source["failed"];
	        this.skipped_actions = source["skipped_actions"];
	        this.bytes_to_write = source["bytes_to_write"];
	        this.bytes_trimmed = source["bytes_trimmed"];
	    }
	}
	export class SkippedFile {
	    path: string;
	    reason: string;
	    code: string;
	    stage: string;
	
	    static createFrom(source: any = {}) {
	        return new SkippedFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	        this.code = source["code"];
	        this.stage = source["stage"];
	    }
	}
	export class RunFlags {
	    unpack: boolean;
	    merge: boolean;
	    cleanup: boolean;
	    trim: boolean;
	    trash_folder: string;
	    output_folder: string;
	    output_name_template: string;
	    builder_ready: boolean;
	    inbox_folder?: string;
	    library_folder?: string;
	    extract?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RunFlags(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.unpack = source["unpack"];
	        this.merge = source["merge"];
	        this.cleanup = source["cleanup"];
	        this.trim = source["trim"];
	        this.trash_folder = source["trash_folder"];
	        this.output_folder = source["output_folder"];
	        this.output_name_template = source["output_name_template"];
	        this.builder_ready = source["builder_ready"];
	        this.inbox_folder = source["inbox_folder"];
	        this.library_folder = source["library_folder"];
	        this.extract = source["extract"];
	    }
	}
	export class Report {
	    mode: string;
	    // Go type: time
	    started_at: any;
	    // Go type: time
	    finished_at: any;
	    folders: string[];
	    options: RunFlags;
	    extract?: ExtractReport;
	    archives: ArchiveReport[];
	    actions: ActionReport[];
	    skipped: SkippedFile[];
	    space: SpaceCheck[];
	    peanuts?: PeanutsReport;
	    summary: Summary;
	    warnings: string[];
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.finished_at = this.convertValues(source["finished_at"], null);
	        this.folders = source["folders"];
	        this.options = this.convertValues(source["options"], RunFlags);
	        this.extract = this.convertValues(source["extract"], ExtractReport);
	        this.archives = this.convertValues(source["archives"], ArchiveReport);
	        this.actions = this.convertValues(source["actions"], ActionReport);
	        this.skipped = this.convertValues(source["skipped"], SkippedFile);
	        this.space = this.convertValues(source["space"], SpaceCheck);
	        this.peanuts = this.convertValues(source["peanuts"], PeanutsReport);
	        this.summary = this.convertValues(source["summary"], Summary);
	        this.warnings = source["warnings"];
	        this.errors = source["errors"];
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

export namespace process {
	
	export class MissingDLC {
	    id: string;
	    name: string;
	    release_date: string;
	
	    static createFrom(source: any = {}) {
	        return new MissingDLC(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.release_date = source["release_date"];
	    }
	}
	export class IncompleteTitle {
	    Attributes: db.TitleAttributes;
	    Meta?: switchfs.ContentMetaAttributes;
	    local_update: number;
	    local_display_version: string;
	    latest_update: number;
	    latest_update_date: string;
	    missing_dlc: MissingDLC[];
	
	    static createFrom(source: any = {}) {
	        return new IncompleteTitle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Attributes = this.convertValues(source["Attributes"], db.TitleAttributes);
	        this.Meta = this.convertValues(source["Meta"], switchfs.ContentMetaAttributes);
	        this.local_update = source["local_update"];
	        this.local_display_version = source["local_display_version"];
	        this.latest_update = source["latest_update"];
	        this.latest_update_date = source["latest_update_date"];
	        this.missing_dlc = this.convertValues(source["missing_dlc"], MissingDLC);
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

export namespace reportexport {
	
	export class Report {
	    kind: string;
	    headers: string[];
	    rows: any[][];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.headers = source["headers"];
	        this.rows = source["rows"];
	    }
	}

}

export namespace settings {
	
	export class LibraryPipelineSettings {
	    keys_path: string;
	    unpack: boolean;
	    merge: boolean;
	    cleanup: boolean;
	    trim: boolean;
	    trash_folder: string;
	    output_folder: string;
	    output_name_template: string;
	    peanuts_check: boolean;
	    peanuts_include_missing: boolean;
	    peanuts_refresh: boolean;
	    peanuts_url: string;
	    inbox_folder: string;
	    library_folder: string;
	
	    static createFrom(source: any = {}) {
	        return new LibraryPipelineSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.keys_path = source["keys_path"];
	        this.unpack = source["unpack"];
	        this.merge = source["merge"];
	        this.cleanup = source["cleanup"];
	        this.trim = source["trim"];
	        this.trash_folder = source["trash_folder"];
	        this.output_folder = source["output_folder"];
	        this.output_name_template = source["output_name_template"];
	        this.peanuts_check = source["peanuts_check"];
	        this.peanuts_include_missing = source["peanuts_include_missing"];
	        this.peanuts_refresh = source["peanuts_refresh"];
	        this.peanuts_url = source["peanuts_url"];
	        this.inbox_folder = source["inbox_folder"];
	        this.library_folder = source["library_folder"];
	    }
	}
	export class LoggingSettings {
	    debug: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LoggingSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.debug = source["debug"];
	    }
	}
	export class DataSourceSettings {
	    titles_url: string;
	    versions_url: string;
	
	    static createFrom(source: any = {}) {
	        return new DataSourceSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.titles_url = source["titles_url"];
	        this.versions_url = source["versions_url"];
	    }
	}
	export class MissingContentSettings {
	    check_for_updates: boolean;
	    check_for_dlc: boolean;
	    ignore_dlc_updates: boolean;
	    ignore_dlc_title_ids: string[];
	    ignore_update_title_ids: string[];
	
	    static createFrom(source: any = {}) {
	        return new MissingContentSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.check_for_updates = source["check_for_updates"];
	        this.check_for_dlc = source["check_for_dlc"];
	        this.ignore_dlc_updates = source["ignore_dlc_updates"];
	        this.ignore_dlc_title_ids = source["ignore_dlc_title_ids"];
	        this.ignore_update_title_ids = source["ignore_update_title_ids"];
	    }
	}
	export class OrganizationSettings {
	    create_folder_per_game: boolean;
	    move_scan_files_to_library: boolean;
	    dlc_folder: string;
	    updates_folder: string;
	    rename_files: boolean;
	    delete_empty_folders: boolean;
	    delete_old_update_files: boolean;
	    folder_name_template: string;
	    allow_unicode_file_names: boolean;
	    file_name_template: string;
	    include_base_type: boolean;
	    process_when_missing_base_game: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OrganizationSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.create_folder_per_game = source["create_folder_per_game"];
	        this.move_scan_files_to_library = source["move_scan_files_to_library"];
	        this.dlc_folder = source["dlc_folder"];
	        this.updates_folder = source["updates_folder"];
	        this.rename_files = source["rename_files"];
	        this.delete_empty_folders = source["delete_empty_folders"];
	        this.delete_old_update_files = source["delete_old_update_files"];
	        this.folder_name_template = source["folder_name_template"];
	        this.allow_unicode_file_names = source["allow_unicode_file_names"];
	        this.file_name_template = source["file_name_template"];
	        this.include_base_type = source["include_base_type"];
	        this.process_when_missing_base_game = source["process_when_missing_base_game"];
	    }
	}
	export class ScanSettings {
	    recursive: boolean;
	    rescan_on_startup: boolean;
	    ignore_file_types: string[];
	    ignore_unsupported_file_types: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ScanSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recursive = source["recursive"];
	        this.rescan_on_startup = source["rescan_on_startup"];
	        this.ignore_file_types = source["ignore_file_types"];
	        this.ignore_unsupported_file_types = source["ignore_unsupported_file_types"];
	    }
	}
	export class PathSettings {
	    library_folder: string;
	    scan_folders: string[];
	    prod_keys: string;
	
	    static createFrom(source: any = {}) {
	        return new PathSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.library_folder = source["library_folder"];
	        this.scan_folders = source["scan_folders"];
	        this.prod_keys = source["prod_keys"];
	    }
	}
	export class ColumnLayout {
	    field: string;
	    visible: boolean;
	    width?: number;
	
	    static createFrom(source: any = {}) {
	        return new ColumnLayout(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.visible = source["visible"];
	        this.width = source["width"];
	    }
	}
	export class TableLayout {
	    columns: ColumnLayout[];
	
	    static createFrom(source: any = {}) {
	        return new TableLayout(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.columns = this.convertValues(source["columns"], ColumnLayout);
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
	export class GUISettings {
	    enabled: boolean;
	    page_size: number;
	    hide_missing_games: boolean;
	    hide_demo_games: boolean;
	    hide_version_string: boolean;
	    remember_window_state: boolean;
	    theme: string;
	    date_format: string;
	    table_layouts?: Record<string, TableLayout>;
	
	    static createFrom(source: any = {}) {
	        return new GUISettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.page_size = source["page_size"];
	        this.hide_missing_games = source["hide_missing_games"];
	        this.hide_demo_games = source["hide_demo_games"];
	        this.hide_version_string = source["hide_version_string"];
	        this.remember_window_state = source["remember_window_state"];
	        this.theme = source["theme"];
	        this.date_format = source["date_format"];
	        this.table_layouts = this.convertValues(source["table_layouts"], TableLayout, true);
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
	export class AppSettings {
	    title_name_overrides: Record<string, string>;
	    schema_version: number;
	    gui: GUISettings;
	    paths: PathSettings;
	    scan: ScanSettings;
	    organization: OrganizationSettings;
	    missing_content: MissingContentSettings;
	    data_sources: DataSourceSettings;
	    logging: LoggingSettings;
	    library_pipeline?: LibraryPipelineSettings;
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title_name_overrides = source["title_name_overrides"];
	        this.schema_version = source["schema_version"];
	        this.gui = this.convertValues(source["gui"], GUISettings);
	        this.paths = this.convertValues(source["paths"], PathSettings);
	        this.scan = this.convertValues(source["scan"], ScanSettings);
	        this.organization = this.convertValues(source["organization"], OrganizationSettings);
	        this.missing_content = this.convertValues(source["missing_content"], MissingContentSettings);
	        this.data_sources = this.convertValues(source["data_sources"], DataSourceSettings);
	        this.logging = this.convertValues(source["logging"], LoggingSettings);
	        this.library_pipeline = this.convertValues(source["library_pipeline"], LibraryPipelineSettings);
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

export namespace switchfs {
	
	export class Content {
	    Text: string;
	    Type: string;
	    ID: string;
	    Size: string;
	    Hash: string;
	    KeyGeneration: string;
	
	    static createFrom(source: any = {}) {
	        return new Content(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Text = source["Text"];
	        this.Type = source["Type"];
	        this.ID = source["ID"];
	        this.Size = source["Size"];
	        this.Hash = source["Hash"];
	        this.KeyGeneration = source["KeyGeneration"];
	    }
	}
	export class NacpTitle {
	    Language: number;
	    Title: string;
	
	    static createFrom(source: any = {}) {
	        return new NacpTitle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Language = source["Language"];
	        this.Title = source["Title"];
	    }
	}
	export class Nacp {
	    TitleName: Record<string, NacpTitle>;
	    Isbn: string;
	    DisplayVersion: string;
	    SupportedLanguageFlag: number;
	
	    static createFrom(source: any = {}) {
	        return new Nacp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.TitleName = this.convertValues(source["TitleName"], NacpTitle, true);
	        this.Isbn = source["Isbn"];
	        this.DisplayVersion = source["DisplayVersion"];
	        this.SupportedLanguageFlag = source["SupportedLanguageFlag"];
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
	export class ContentMetaAttributes {
	    title_id: string;
	    version: number;
	    type: string;
	    Contents: Record<string, Content>;
	    Ncap?: Nacp;
	
	    static createFrom(source: any = {}) {
	        return new ContentMetaAttributes(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title_id = source["title_id"];
	        this.version = source["version"];
	        this.type = source["type"];
	        this.Contents = this.convertValues(source["Contents"], Content, true);
	        this.Ncap = this.convertValues(source["Ncap"], Nacp);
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

