import type { RouteLocationRaw } from 'vue-router';

/** Categories searched by the global command palette, in display order. */
export type GlobalSearchCategory = 'device' | 'automation' | 'integration' | 'page' | 'setting';

export const GLOBAL_SEARCH_CATEGORIES: readonly GlobalSearchCategory[] = [
  'device',
  'automation',
  'integration',
  'page',
  'setting',
];

export const GLOBAL_SEARCH_CATEGORY_LABELS: Readonly<Record<GlobalSearchCategory, string>> = {
  device: 'Devices',
  automation: 'Automations',
  integration: 'Integrations',
  page: 'Pages',
  setting: 'Settings',
};

/** Maximum rendered results and per-category bound for the palette. */
export const GLOBAL_SEARCH_LIMIT = 24;
export const GLOBAL_SEARCH_PER_CATEGORY = 8;

/** One navigation target offered by the global search palette. */
export interface GlobalSearchCandidate {
  id: string;
  category: GlobalSearchCategory;
  title: string;
  description?: string;
  keywords?: readonly string[];
  /** Optional SVG path data owned by the caller's presentation layer. */
  icon?: string;
  to: RouteLocationRaw;
}

/** Results for one category in the palette's fixed display order. */
export interface GlobalSearchGroup {
  category: GlobalSearchCategory;
  label: string;
  items: GlobalSearchCandidate[];
}

interface ScoredCandidate {
  candidate: GlobalSearchCandidate;
  title: string;
  titleMatchCount: number;
  titleScore: number;
  secondaryScore: number;
}

function foldSearchText(value: string | null | undefined): string {
  return (value ?? '')
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/\s+/g, ' ')
    .trim();
}

function tokensOf(value: string): string[] {
  return value.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
}

/**
 * Scores one normalized field against a token. Exact and prefix matches rank above
 * word-prefix and substring matches; zero means the token is absent from the field.
 */
function fieldMatchScore(field: string, token: string): number {
  if (!field) return 0;
  if (field === token) return 100;
  if (field.startsWith(token)) return 70;
  if (tokensOf(field).some((word) => word.startsWith(token))) return 50;
  if (field.includes(token)) return 20;
  return 0;
}

/**
 * Compares one token against the three field tiers. Any title match is tracked separately
 * from description/keyword evidence so every title-bearing candidate outranks non-title matches.
 */
function tokenFieldQuality(
  title: string,
  description: string,
  keywords: readonly string[],
  token: string
): { title: number; secondary: number } {
  const titleQuality = fieldMatchScore(title, token);
  const descriptionQuality = fieldMatchScore(description, token) * 1.5;
  let keywordQuality = 0;
  for (const keyword of keywords) {
    keywordQuality = Math.max(keywordQuality, fieldMatchScore(keyword, token) * 1.2);
  }
  return { title: titleQuality, secondary: Math.max(descriptionQuality, keywordQuality) };
}

function compareScoredCandidates(left: ScoredCandidate, right: ScoredCandidate): number {
  return (
    right.titleMatchCount - left.titleMatchCount ||
    right.titleScore - left.titleScore ||
    right.secondaryScore - left.secondaryScore ||
    left.title.localeCompare(right.title, undefined, { sensitivity: 'base' }) ||
    left.candidate.category.localeCompare(right.candidate.category) ||
    left.candidate.id.localeCompare(right.candidate.id)
  );
}

/**
 * Filters, ranks and bounds palette candidates for a query.
 *
 * Matching is case- and diacritic-insensitive; every whitespace-separated query token
 * must match at least one title, description or keyword field. Candidates with title
 * matches rank first, then title match quality/count and secondary fields. An empty query
 * returns no results so the caller can show guidance. Results are capped per category
 * and overall.
 *
 * @param query Raw user input; empty/whitespace yields `[]`.
 * @param candidates Owned or shared candidate descriptions; inputs are not mutated.
 * @param limits Optional bounds override (for tests/callers); defaults to the palette caps.
 * @returns Ranked candidates, preserving input candidates by reference and deterministic order.
 */
export function searchCandidates(
  query: string,
  candidates: readonly GlobalSearchCandidate[],
  limits: { limit?: number; perCategory?: number } = {}
): GlobalSearchCandidate[] {
  const normalized = foldSearchText(query);
  if (!normalized) return [];
  const tokens = normalized.split(' ').filter(Boolean);
  const titles = candidates.map((candidate) => foldSearchText(candidate.title));
  const descriptions = candidates.map((candidate) => foldSearchText(candidate.description ?? ''));
  const keywordLists = candidates.map((candidate) =>
    (candidate.keywords ?? [])
      .filter((keyword): keyword is string => typeof keyword === 'string')
      .map(foldSearchText)
      .filter(Boolean)
  );

  const matches: ScoredCandidate[] = [];
  for (let index = 0; index < candidates.length; index += 1) {
    const title = titles[index];
    let titleMatchCount = 0;
    let titleScore = 0;
    let secondaryScore = 0;
    let matchedAll = true;
    for (const token of tokens) {
      const quality = tokenFieldQuality(title, descriptions[index], keywordLists[index], token);
      if (!quality.title && !quality.secondary) {
        matchedAll = false;
        break;
      }
      if (quality.title) {
        titleMatchCount += 1;
        titleScore += quality.title;
      }
      secondaryScore += quality.secondary;
    }
    if (!matchedAll) continue;
    if (title === normalized) titleScore += 200;
    matches.push({
      candidate: candidates[index],
      title,
      titleMatchCount,
      titleScore,
      secondaryScore,
    });
  }

  matches.sort(compareScoredCandidates);
  const limit = Math.max(0, limits.limit ?? GLOBAL_SEARCH_LIMIT);
  const perCategory = Math.max(0, limits.perCategory ?? GLOBAL_SEARCH_PER_CATEGORY);
  const counts = new Map<GlobalSearchCategory, number>();
  const result: GlobalSearchCandidate[] = [];
  for (const match of matches) {
    if (result.length >= limit) break;
    const categoryCount = counts.get(match.candidate.category) ?? 0;
    if (categoryCount >= perCategory) continue;
    counts.set(match.candidate.category, categoryCount + 1);
    result.push(match.candidate);
  }
  return result;
}

/**
 * Groups ranked candidates in the fixed palette category order.
 *
 * Empty groups are omitted; candidate order within each group is preserved.
 *
 * @param results Candidate list, typically from {@link searchCandidates}; not mutated.
 * @returns Non-empty groups with category labels for rendering.
 */
export function groupSearchResults(results: readonly GlobalSearchCandidate[]): GlobalSearchGroup[] {
  const byCategory = new Map<GlobalSearchCategory, GlobalSearchCandidate[]>();
  for (const category of GLOBAL_SEARCH_CATEGORIES) byCategory.set(category, []);
  for (const result of results) {
    byCategory.get(result.category)?.push(result);
  }
  return GLOBAL_SEARCH_CATEGORIES.map((category) => ({
    category,
    label: GLOBAL_SEARCH_CATEGORY_LABELS[category],
    items: byCategory.get(category) ?? [],
  })).filter((group) => group.items.length > 0);
}
