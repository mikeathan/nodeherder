/** One native select choice; values keep their JSON type through the option index. */
export type SelectOption = { value: unknown; label: string; disabled?: boolean };

/** One searchable select choice; icon is an optional MDI path for the leading glyph. */
export type SearchSelectOption = SelectOption & { icon?: string };
