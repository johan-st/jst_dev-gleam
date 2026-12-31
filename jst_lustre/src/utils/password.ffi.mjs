// Match Go's unicode.IsDigit, unicode.IsPunct and unicode.IsSymbol.
export const has_digit = value => /\p{Nd}/u.test(value);
export const has_special = value => /[\p{P}\p{S}]/u.test(value);
