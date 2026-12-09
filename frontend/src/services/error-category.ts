/**
 * Reads the hub's bounded `{error}` category from a failed JSON response.
 *
 * Services use it to map failures to user-facing guidance; it returns an
 * empty string when the body is not that shape (plain-text failures, empty
 * bodies), so callers always have a status-based fallback. Clones the
 * response, leaving the original body readable for other handlers.
 */
export async function errorCategory(response: Response): Promise<string> {
  try {
    const payload: unknown = await response.clone().json();
    if (typeof payload === 'object' && payload !== null && typeof (payload as { error?: unknown }).error === 'string') {
      return (payload as { error: string }).error;
    }
  } catch {
    // Non-JSON failures fall through to the caller's status-based message.
  }
  return '';
}
