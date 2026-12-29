### Dependencies

- `parse5` 8.0.1 → 8.1.1 (with `entities` 8.0.0 → 9.0.0), clearing GHSA-wp8c-jm64-5g84 (high), a denial of service in surrogate-pair handling. It is a development-only transitive dependency of `jsdom`; the shipped binary and runtime image are unaffected.
