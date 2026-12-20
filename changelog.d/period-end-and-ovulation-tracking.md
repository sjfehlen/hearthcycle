### Added

- **Mark the last day of a period.** `POST /api/v1/days/{date}/period-end` (period scope for API
  keys) and a "Last day of period" button on the dashboard and in the calendar day editor. Unlogged
  days since the period started become period days, and the running period ends on that day
  instead of at the configured period length, so the period length average and the projected band
  follow what was recorded. `DELETE` on the same path removes the mark. Days carry `period_end`.
- **Ovulation tracking.** A new "Track ovulation" setting shows an LH (ovulation) test result
  (`ovulation_test`: none, negative, positive, peak) and an "Ovulated today" mark (`ovulation`) on the
  day forms. A marked ovulation day, or the day after the first peak (else positive) LH test,
  confirms the current cycle's ovulation like a temperature shift does, and feeds the personal
  luteal-phase estimate for past cycles. Both fields are in the day API, the change feed and the
  JSON/CSV export and import. `GET /api/v1/users/current/settings` reports `tracking.show_ovulation`.
