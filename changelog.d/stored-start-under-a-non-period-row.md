### Fixed

- **A stored last period start hidden under a later non-period row can be seen and removed.**
  When a mood or symptom was saved on the date of the stored start (from onboarding or Settings),
  the cycle list still counted that date as a cycle start, but the day editor showed the period
  unticked and nothing could clear it. The day editor and Today form now show the period ticked
  there, and un-ticking it withdraws the stored start. Over the API, `DELETE
  /api/v1/days/{date}/cycle-start` or a `PATCH` stating `is_period: false` withdraws it, and
  `/api/v1/cycles` flags such a start with `from_stored_start: true`.
