import type { Card, Column } from "./types";

// The search of the board runs in the browser: a card stays while every word
// of the query is found in it, the rest leave the columns. Searched: the
// number, the parent, the title and the assignee (mapus#3286).

export function normalize(text: string): string {
  return text.toLocaleLowerCase("ru-RU").replace(/ё/g, "е");
}

export function queryWords(query: string): string[] {
  return normalize(query).split(/\s+/).filter((word) => word !== "");
}

// "3246", "#3246" or "datus#250": a task by its number. Without a repository
// the number is looked for in every one.
const refWord = /^(?:([a-z0-9_.-]*)#)?(\d+)$/;

function sameRef(word: RegExpExecArray, number: number, repo: string | undefined): boolean {
  const named = word[1] ?? "";
  return Number(word[2]) === number && (named === "" || named === normalize(repo ?? ""));
}

function wordMatches(word: string, card: Card, text: string): boolean {
  const ref = refWord.exec(word);
  if (ref) {
    if (sameRef(ref, card.number, card.repo)) return true;
    if (card.parent && sameRef(ref, card.parent.number, card.parent.repo)) return true;
    // A number in the title ("после #3237") counts too, a bare number only.
    return ref[1] === undefined && text.includes(word);
  }
  return text.includes(word);
}

// The words a card is found by besides its numbers: the title, the assignee
// and the repository ("datus" finds the tasks of Datus). A hidden card shows
// no title, so it is not searched either.
function cardText(card: Card): string {
  return normalize([card.hidden ? "" : (card.title ?? ""), card.assignee ?? "", card.repo ?? ""].join("\n"));
}

export function cardMatches(card: Card, words: string[]): boolean {
  if (words.length === 0) return true;
  const text = cardText(card);
  return words.every((word) => wordMatches(word, card, text));
}

// A column with only the cards found; its count follows them.
export function filterColumn(column: Column, words: string[]): Column {
  if (words.length === 0) return column;
  const cards = column.cards.filter((card) => cardMatches(card, words));
  return { ...column, cards, count: cards.length };
}

// The query lives in the address too (?q=3246), so a link opens the board
// already filtered (the owner, 22.12.2026). The address follows the typing a
// moment later, by replaceState: no history entry and no page view per key.
export const queryParam = "q";
export const addressDelayMs = 400;

export function readQuery(search: string): string {
  return new URLSearchParams(search).get(queryParam) ?? "";
}

// The path, query and hash of `href` with the query set, or dropped when empty.
export function withQuery(href: string, query: string): string {
  const url = new URL(href);
  const text = query.trim();
  if (text === "") url.searchParams.delete(queryParam);
  else url.searchParams.set(queryParam, text);
  return url.pathname + url.search + url.hash;
}
