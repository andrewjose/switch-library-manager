// Genre and release-date filters for the Library tab. Pure functions so they
// can be unit tested without a browser.

export const EMPTY_CATALOG_FILTER = Object.freeze({genre: "", from: "", to: ""});

// Genres arrive as an array from Go; Tabulator's mutator may already have
// joined them into "A, B" text, so accept both.
export function genreList(value) {
    const items = Array.isArray(value) ? value : String(value ?? "").split(",");
    const seen = new Set();
    for (const item of items) {
        const text = String(item ?? "").trim();
        if (text) seen.add(text);
    }
    return [...seen];
}

// Sorted distinct genres of the library rows.
export function genreOptions(rows) {
    const byKey = new Map();
    for (const row of rows || []) {
        for (const genre of genreList(row && row.genres)) {
            const key = genre.toLowerCase();
            if (!byKey.has(key)) byKey.set(key, genre);
        }
    }
    return [...byKey.values()].sort((a, b) => a.localeCompare(b));
}

// The catalog writes "0" (or nothing) for an unknown date.
function knownDate(value) {
    return typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value) ? value : "";
}

export function catalogFilterActive(filter) {
    return Boolean(filter && (filter.genre || filter.from || filter.to));
}

// Whether a row passes the genre / release-date filter. A row with an unknown
// release date never passes a date bound. Dates compare as YYYY-MM-DD text.
export function catalogRowMatches(data, filter) {
    if (!catalogFilterActive(filter)) return true;
    if (filter.genre) {
        const wanted = filter.genre.toLowerCase();
        if (!genreList(data && data.genres).some(genre => genre.toLowerCase() === wanted)) return false;
    }
    if (filter.from || filter.to) {
        const date = knownDate(data && data.release_date);
        if (!date) return false;
        if (filter.from && date < filter.from) return false;
        if (filter.to && date > filter.to) return false;
    }
    return true;
}

// Keep the chosen genre only if the library still has it.
export function normalizeCatalogFilter(filter, options) {
    const next = Object.assign({}, EMPTY_CATALOG_FILTER, filter);
    if (next.genre && !options.some(genre => genre.toLowerCase() === next.genre.toLowerCase())) next.genre = "";
    return next;
}
