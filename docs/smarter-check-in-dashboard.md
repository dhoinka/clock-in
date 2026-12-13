# Smarter check-in dashboard

The home screen should answer **“When can I leave today?”** at a glance. Keep the clock and check-in action together. Give the expected checkout time the largest type on the page.

## Desktop · checked in

```text
  Good afternoon                                  Mon, 14 Dec · 13:30

  ┌──────────────────────────────────────────┐  ┌─────────────────────┐
  │ Expected checkout                        │  │ ● Checked in        │
  │                                          │  │   since 08:30       │
  │   17:00                                  │  │                     │
  │                                          │  │   [ ■ Check out ]   │
  │ 3h work left + 30m automatic break        │  │                     │
  │                                          │  ├─────────────────────┤
  │ ████████████████████░░░░░░░░░░░░  63%    │  │ Overtime balance    │
  │ 5h worked of 8h today                    │  │ +2h 15m             │
  │                                          │  │ Through yesterday   │
  └──────────────────────────────────────────┘  └─────────────────────┘
```

At 13:30, five hours have elapsed since 08:30. Continuing in the same session until 17:00 logs eight hours after the configured 30-minute deduction. The estimate assumes continuous check-in. Checking out for lunch changes the calculation when work resumes.

## Mobile · after the break deduction

```text
  Mon, 14 Dec             15:00
  ● Checked in since 08:30

  Expected checkout
  17:00
  2h work left
  30m break already deducted

  ███████████████░░░░░  75%
  6h worked of 8h today

  [       ■ Check out       ]

  Overtime balance    +2h 15m
  Through yesterday
```

Use the same content on both layouts. Stack the action immediately below progress on narrow screens. Keep the existing play and square icons with visible text labels. Use a labeled native progress element and readable totals. Announce status changes and warnings once, without announcing every clock tick.

## Forgotten checkout

Place a warning above the cards only when an earlier local date has an open standard entry.

```text
  ⚠ Missing checkout on Fri, 11 Dec
    Started at 08:42. Your balance may change after you fix it.
    [ Review booking ↗ ]
```

Open the matching month and date in Bookings using the existing editor. For multiple affected dates, show the oldest first and the count remaining. Keep today's toggle available. Never infer an end time or close an entry automatically. Refresh after saving and remove the warning once resolved.

## Other states

| Situation | Main message | Action |
| --- | --- | --- |
| Before the first entry at 08:30 | “Check in now to finish at 17:00” with 0 of 8h worked | Check in |
| Checked out after 4h, returning at 13:00 | “Resume now to finish at 17:00” with 4h left | Check in |
| Target met while working | “You can leave now” with 100% progress and actual worked time | Check out |
| Checked out after 8h 20m | “Done for today” with 8h 20m worked of 8h | Check in |
| Holiday, event or unscheduled day | “No work scheduled” with any logged time and no percentage | Keep the current toggle |
| Status unavailable | Show “Couldn’t confirm your status” and a retry button. Hide stale figures | Retry before toggling |

## Calculation decisions

- Use the API's local date and existing schedule. Daily progress uses credited standard time (`gross`) divided by today's target. Clamp the bar to 0–100% and reserve 100% for completion. Corrections affect the balance only. Banked overtime does not shorten today's target.
- Remaining work is the positive difference between target and credited time. To forecast checkout, project the current session, or a new one starting now, until the target is first reached. Reuse the rule in [balance.go](../api/internal/worklog/balance.go). Only the first standard session incurs the configured deduction, and only if it exceeds six hours. Test the candidate finish before adding a break. A six-hour target can finish at exactly six hours.
- Show a pending deduction separately. Once applied, it is already reflected in credited time. Progress can briefly fall as the threshold passes. Explain this with “30m break deducted” and keep the forecast stable. Round the finish up to the next whole minute when necessary. If it crosses midnight, show “Target won’t be reached today” and refresh at rollover.
- Show a signed balance with an explicit cutoff. While checked in, show the previous day's closing balance. When checked out, include today's recorded totals and label “Through today” if there are entries. Before the first entry, carry forward the previous closing balance. Flag unresolved history as provisional.

## Implementation notes

1. **Go worklog service.** Add a forecast helper with an injected time and shared break logic. In [clock.go](../api/internal/worklog/clock.go), handle empty days without returning an empty dashboard. Read the prior closing balance even when today's row is missing. Preserve existing ledger and snapshot behavior.
2. **History and API.** Query earlier open standard entries by workday date, returning the oldest start, date and affected date count. Regenerate sqlc. Extend both GET and POST `/status` with the same `dashboard` object. Keep existing fields intact.

   | Dashboard field | Format |
   | --- | --- |
   | `asOf`, `sessionStart`, `expectedCheckout` | ISO local date-time, last two nullable |
   | `target`, `remainingWork`, `pendingBreak`, `deductedBreak`, `overtimeBalance` | Existing API duration strings |
   | `progress` | Integer percentage, 0–100 |
   | `balanceThrough` | ISO date |
   | `missingCheckout` | Nullable object with `date`, `start` and `dateCount` |

3. **Angular.** Update the Zod schema, service mapping and [check-in component](../web/src/app/features/home/checkin/checkin.component.ts). Use computed signals for display states. Retain the existing ten-second refresh, refresh on focus and local day change, and prevent an older poll from overwriting a toggle response. Add a date link such as `/bookings?date=2026-12-11` and open the editor after monthly data loads.
4. **Verify.** Cover both status routes, empty history, signed balances, corrections, split sessions, zero break, the six-hour boundary, events and midnight. Check that fixing an older entry invalidates and advances the snapshot correctly. Test Angular states, stale responses, keyboard operation and the warning link across months. Run Go tests with a test PostgreSQL database, Angular component tests, lint and build.
