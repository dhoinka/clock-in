package com.gloomstone.clockin.worklog.service

import com.gloomstone.clockin.shared.exception.BadRequestException
import com.gloomstone.clockin.worklog.domain.*
import com.gloomstone.clockin.worklog.dto.TimeEntryResponse
import com.gloomstone.clockin.worklog.dto.UpdateWorkdayRequest
import com.gloomstone.clockin.worklog.repository.DayRepository
import com.gloomstone.clockin.worklog.repository.TimeEntryRepository
import org.assertj.core.api.Assertions.assertThat
import org.assertj.core.api.Assertions.assertThatThrownBy
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.mockito.kotlin.*
import java.time.*
import java.util.*

class WorklogServiceRegressionTest {
    private val entries: TimeEntryRepository = mock()
    private val days: DayRepository = mock()
    private val snapshots: SnapshotService = mock()
    private val settings: SettingService = mock()
    private val events: EventService = mock()
    private val holidays: HolidayService = mock()
    private lateinit var service: WorklogService
    private val date = LocalDate.of(2026, 9, 8)
    private val clock = Clock.fixed(Instant.parse("2026-09-08T12:00:00Z"), ZoneId.of("Europe/Berlin"))

    @BeforeEach
    fun setUp() {
        service = WorklogService(entries, days, snapshots, settings, events, holidays, clock)
        whenever(settings.get()).thenReturn(Setting(Duration.ofHours(8), Duration.ofMinutes(30), 31))
        whenever(snapshots.get()).thenReturn(Snapshot())
        whenever(events.findByDate(any())).thenReturn(emptyList())
        whenever(days.save(any<Workday>())).thenAnswer { invocation -> invocation.arguments[0] }
    }

    @Test
    fun `monthly worklog fills gaps in date order and preserves saved days in leap February`() {
        val first = LocalDate.of(2024, 2, 1)
        val last = first.withDayOfMonth(29)
        val savedDay = Workday(first.withDayOfMonth(14))
        whenever(days.findAllByDateGreaterThanEqualAndDateLessThanEqualOrderByDate(first, last))
            .thenReturn(listOf(savedDay))

        val month = service.getEntries(savedDay.date)

        assertThat(month.map { day -> day.date }).containsExactlyElementsOf(first.datesUntil(last.plusDays(1)).toList())
        assertThat(month[13]).isSameAs(savedDay)
        assertThat(month[2].isWorkday).isFalse()
        assertThat(month.last().isWorkday).isTrue()
    }

    @Test
    fun `a later standard entry over six hours does not trigger a break`() {
        val day = Workday(date)
        whenever(days.findByDate(date)).thenReturn(day)
        whenever(days.findAllByOrderByDate()).thenReturn(listOf(day))
        val entries = listOf(
            TimeEntryResponse(EntryType.STANDARD.value, date.atTime(8, 0), date.atTime(9, 0)),
            TimeEntryResponse(EntryType.STANDARD.value, date.atTime(10, 0), date.atTime(17, 0)),
        )

        val updated = service.update(UpdateWorkdayRequest(date, entries))

        assertThat(updated.gross).isEqualTo(Duration.ofHours(8))
        assertThat(updated.balance).isEqualTo(Duration.ZERO)
        verify(snapshots).invalidateFrom(date)
        verify(snapshots).advanceTo(day)
    }

    @Test
    fun `global update deducts configured break from a standard entry over six hours`() {
        val day = Workday(date)
        whenever(days.findByDate(date)).thenReturn(day)
        whenever(days.findAllByOrderByDate()).thenReturn(listOf(day))
        val request = UpdateWorkdayRequest(
            date, listOf(
                TimeEntryResponse(
                    EntryType.STANDARD.value,
                    LocalDateTime.of(2026, 9, 8, 8, 0),
                    LocalDateTime.of(2026, 9, 8, 15, 0)
                )
            )
        )

        val updated = service.update(request)

        assertThat(updated.gross).isEqualTo(Duration.ofHours(6).plusMinutes(30))
        assertThat(updated.balance).isEqualTo(Duration.ofHours(-1).plusMinutes(-30))
        verify(snapshots).invalidateFrom(date)
        verify(snapshots).advanceTo(day)
    }

    @Test
    fun `recording an entry invalidates and refreshes the snapshot`() {
        val day = Workday(date)
        whenever(days.findByDate(date)).thenReturn(day)
        whenever(days.findAllByOrderByDate()).thenReturn(listOf(day))

        service.recordEntry()

        verify(snapshots).invalidateFrom(date)
        verify(snapshots).advanceTo(day)
    }

    @Test
    fun `balance synchronizes holidays before reading the snapshot and treats them as non-workdays`() {
        val day = Workday(date)
        val holiday = Event(
            title = "Regional holiday",
            type = EventType.HOLIDAY,
            start = date,
            end = date,
            status = EventStatus.APPROVED,
        )
        whenever(days.findFirstByOrderByDateAsc()).thenReturn(day)
        whenever(days.findAllByOrderByDate()).thenReturn(listOf(day))
        whenever(events.findByDate(date)).thenReturn(listOf(holiday))

        val result = service.calcBalance()

        assertThat(result.single().isWorkday).isFalse()
        assertThat(result.single().balance).isEqualTo(Duration.ZERO)
        inOrder(holidays, snapshots) {
            verify(holidays).ensureYearLoaded(2026)
            verify(snapshots).get()
        }
    }

    @Test
    fun `global update applies correction entries to the running balance`() {
        val day = Workday(date)
        whenever(days.findByDate(date)).thenReturn(day)
        whenever(days.findAllByOrderByDate()).thenReturn(listOf(day))
        val request = UpdateWorkdayRequest(
            date, listOf(
                TimeEntryResponse(
                    EntryType.STANDARD.value,
                    LocalDateTime.of(2026, 9, 8, 8, 0),
                    LocalDateTime.of(2026, 9, 8, 12, 0)
                ),
                TimeEntryResponse(
                    EntryType.STANDARD.value,
                    LocalDateTime.of(2026, 9, 8, 12, 0),
                    LocalDateTime.of(2026, 9, 8, 16, 0)
                ),
                TimeEntryResponse(EntryType.CORRECTION.value, duration = "-1h")
            )
        )

        val updated = service.update(request)

        assertThat(updated.balance).isEqualTo(Duration.ofHours(-1))
    }

    @Test
    fun `global update rejects more than one correction entry`() {
        val request = UpdateWorkdayRequest(
            date, listOf(
                TimeEntryResponse(EntryType.CORRECTION.value, duration = "-1h"),
                TimeEntryResponse(EntryType.CORRECTION.value, duration = "30m"),
            )
        )

        assertThatThrownBy { service.update(request) }
            .isInstanceOf(BadRequestException::class.java)
            .hasMessage("Only one correction entry is allowed per day")

        verify(entries, never()).deleteAll(any<Iterable<TimeEntry>>())
    }

    @Test
    fun `update validates every entry before modifying persisted data`() {
        val request = UpdateWorkdayRequest(
            date, listOf(
                TimeEntryResponse("unexpected"),
            )
        )

        assertThatThrownBy { service.update(request) }
            .isInstanceOf(BadRequestException::class.java)
            .hasMessage("Unknown entry type: unexpected")

        verify(days, never()).findByDate(any())
        verify(entries, never()).deleteAll(any<Iterable<TimeEntry>>())
    }

    @Test
    fun `update rejects malformed correction durations`() {
        val request = UpdateWorkdayRequest(
            date, listOf(
                TimeEntryResponse(EntryType.CORRECTION.value, duration = "not-a-duration"),
            )
        )

        assertThatThrownBy { service.update(request) }
            .isInstanceOf(BadRequestException::class.java)
            .hasMessage("Invalid correction duration: not-a-duration")

        verify(entries, never()).deleteAll(any<Iterable<TimeEntry>>())
    }

    @Test
    fun `update rejects an end time before its start time`() {
        val request = UpdateWorkdayRequest(
            date, listOf(
                TimeEntryResponse(
                    EntryType.STANDARD.value,
                    start = LocalDateTime.of(2026, 9, 8, 12, 0),
                    end = LocalDateTime.of(2026, 9, 8, 8, 0),
                ),
            )
        )

        assertThatThrownBy { service.update(request) }
            .isInstanceOf(BadRequestException::class.java)
            .hasMessage("Entry end time must not be before its start time")

        verify(entries, never()).deleteAll(any<Iterable<TimeEntry>>())
    }

    @Test
    fun `delete operations are global and do not require ownership`() {
        val entry = TimeEntry(LocalDateTime.of(2026, 9, 8, 8, 0), Workday(date))
        whenever(entries.findById(42)).thenReturn(Optional.of(entry))

        service.delete(42)
        service.deleteAll()

        verify(entries).delete(entry)
        verify(entries).deleteAll()
        verify(days).deleteAll()
        verify(snapshots, times(2)).delete()
    }
}
