import assert from "node:assert/strict";
import test from "node:test";
import {
    EMPTY_CATALOG_FILTER, catalogFilterActive, catalogRowMatches, genreList, genreOptions, normalizeCatalogFilter
} from "../frontend/library_filters.js";

const rows = [
    {genres: ["Action", "Adventure"], release_date: "2022-01-15"},
    {genres: ["Puzzle"], release_date: "2019-06-01"},
    {genres: "RPG, Action", release_date: ""},
    {genres: null, release_date: "0"}
];

test("genre lists accept arrays and joined text", () => {
    assert.deepEqual(genreList(["A", " B ", "", "A"]), ["A", "B"]);
    assert.deepEqual(genreList("RPG, Action,, "), ["RPG", "Action"]);
    assert.deepEqual(genreList(null), []);
});

test("genre options are distinct, case-insensitive and sorted", () => {
    assert.deepEqual(genreOptions([...rows, {genres: ["action"]}]), ["Action", "Adventure", "Puzzle", "RPG"]);
    assert.deepEqual(genreOptions(null), []);
});

test("no filter matches everything", () => {
    assert.equal(catalogFilterActive(EMPTY_CATALOG_FILTER), false);
    assert.ok(rows.every(row => catalogRowMatches(row, EMPTY_CATALOG_FILTER)));
});

test("genre filter matches whole genres", () => {
    const filter = {...EMPTY_CATALOG_FILTER, genre: "action"};
    assert.deepEqual(rows.map(row => catalogRowMatches(row, filter)), [true, false, true, false]);
    assert.equal(catalogRowMatches({genres: ["Actions"]}, filter), false);
});

test("date bounds are inclusive and exclude unknown dates", () => {
    assert.deepEqual(rows.map(row => catalogRowMatches(row, {...EMPTY_CATALOG_FILTER, from: "2020-01-01"})), [true, false, false, false]);
    assert.deepEqual(rows.map(row => catalogRowMatches(row, {...EMPTY_CATALOG_FILTER, to: "2019-06-01"})), [false, true, false, false]);
    assert.equal(catalogRowMatches(rows[0], {...EMPTY_CATALOG_FILTER, from: "2022-01-15", to: "2022-01-15"}), true);
});

test("genre and date combine", () => {
    const filter = {genre: "Action", from: "2021-01-01", to: ""};
    assert.deepEqual(rows.map(row => catalogRowMatches(row, filter)), [true, false, false, false]);
});

test("a genre the library no longer has is dropped", () => {
    assert.equal(normalizeCatalogFilter({genre: "Racing", from: "2020-01-01"}, ["Action"]).genre, "");
    assert.equal(normalizeCatalogFilter({genre: "action"}, ["Action"]).genre, "action");
    assert.deepEqual(normalizeCatalogFilter(undefined, []), EMPTY_CATALOG_FILTER);
});
