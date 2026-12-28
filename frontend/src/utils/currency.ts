/**
 * Money formatting for household cost estimates.
 *
 * Values are always major currency units (for example pounds, not pence). Missing or
 * non-finite input returns the caller's placeholder (an em dash by default) so a failed
 * estimate never renders as zero money.
 */

export type CurrencyFormatOptions = {
  /** Minimum and maximum fraction digits; defaults to two for whole-currency amounts. */
  digits?: number;
  /** Placeholder for missing or non-finite values; defaults to an em dash. */
  missing?: string;
};

/**
 * Formats a monetary amount in major currency units for the viewer's locale.
 *
 * Unknown or non-ISO currency codes fall back to a plain `CODE 12.34` string instead of
 * throwing, because stored settings are validated but newer currency codes may be unknown
 * to older browser ICU data.
 *
 * @param value Amount in major currency units, or null/undefined when unavailable.
 * @param currency Three-letter ISO-4217 code such as `GBP`.
 * @param options Fraction-digit override and missing placeholder.
 * @returns Localized currency text, a safe fallback, or the missing placeholder.
 */
export function formatCurrency(
  value: number | null | undefined,
  currency: string,
  options: CurrencyFormatOptions = {}
): string {
  if (value == null || !Number.isFinite(value)) return options.missing ?? '—';
  const code = (currency ?? '').trim().toUpperCase();
  const digits = options.digits ?? 2;
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency: code,
      minimumFractionDigits: digits,
      maximumFractionDigits: digits,
    }).format(value);
  } catch {
    const amount = value.toFixed(digits);
    return code ? `${code} ${amount}` : amount;
  }
}
