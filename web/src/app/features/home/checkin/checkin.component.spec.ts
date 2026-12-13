import { provideRouter } from '@angular/router';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { CheckinComponent } from './checkin.component';
import { WorklogService } from '../../../core/services/worklog.service';
import {
  statusResponseSchema,
  StatusResponse,
} from '../../../core/models/worklog.model';

describe('CheckinComponent', () => {
  let component: CheckinComponent;
  let fixture: ComponentFixture<CheckinComponent>;
  let worklogServiceMock: {
    getStatus: ReturnType<typeof vi.fn>;
    postStatus: ReturnType<typeof vi.fn>;
  };

  const defaultStatus: StatusResponse = {
    dashboard: {
      asOf: '2026-09-04T13:30:00',
      sessionStart: null,
      expectedCheckout: '2026-09-04T17:00:00',
      target: '8h',
      remainingWork: '3h',
      progress: 63,
      pendingBreak: '30m',
      deductedBreak: '0m',
      overtimeBalance: '+2h 15m',
      balanceThrough: '2026-09-03',
      missingCheckout: null,
    },
    checkedIn: false,
    balance: '08:00',
    gross: '5h',
  };

  beforeEach(async () => {
    worklogServiceMock = {
      getStatus: vi.fn().mockResolvedValue(defaultStatus),
      postStatus: vi.fn().mockResolvedValue({
        dashboard: {
          ...defaultStatus.dashboard,
          sessionStart: '2026-09-04T08:30:00',
        },
        checkedIn: true,
        balance: '04:00',
        gross: '04:30',
      } satisfies StatusResponse),
    };

    await TestBed.configureTestingModule({
      imports: [CheckinComponent],
      providers: [
        provideRouter([]),
        { provide: WorklogService, useValue: worklogServiceMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(CheckinComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    component.ngOnDestroy();
    vi.clearAllTimers();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('renders the forecast, progress, balance and warning link', async () => {
    worklogServiceMock.getStatus.mockResolvedValue(
      statusResponseSchema.parse({
        ...defaultStatus,
        checkedIn: true,
        dashboard: {
          ...defaultStatus.dashboard,
          sessionStart: '2026-09-04T08:30:00',
          missingCheckout: {
            date: '2026-08-31',
            start: '2026-08-31T09:00:00',
            dateCount: 2,
          },
        },
      }),
    );
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    const page: HTMLElement = fixture.nativeElement;
    expect(page.textContent).toContain('17:00');
    expect(page.textContent).toContain('3h work left');
    expect(page.textContent).toContain('30m automatic break');
    expect(page.textContent).toContain('+2h 15m');
    expect(page.querySelector('progress')?.value).toBe(63);
    expect(page.querySelector('a')?.href).toContain(
      '/bookings?date=2026-08-31',
    );
  });

  it('does not replace a successful toggle with an older poll', async () => {
    await component.refresh();
    let resolve!: (value: StatusResponse) => void;
    worklogServiceMock.getStatus.mockReturnValue(
      new Promise<StatusResponse>((done) => (resolve = done)),
    );
    const poll = component.refresh();
    await component.handleClick();
    resolve(defaultStatus);
    await poll;
    expect(component.model()?.checkedIn).toBe(true);
    expect(worklogServiceMock.postStatus).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['0m', 0, 'No work scheduled'],
    ['8h', 100, 'Done for today'],
  ])(
    'hides the estimate for %s at %i percent',
    async (target, progress, label) => {
      worklogServiceMock.getStatus.mockResolvedValue({
        ...defaultStatus,
        dashboard: { ...defaultStatus.dashboard, target, progress },
      });
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();
      expect(fixture.nativeElement.textContent).toContain(label);
      expect(fixture.nativeElement.textContent).not.toContain('17:00');
    },
  );

  it('should set isLoading to false after handleClick resolves', async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    await component.handleClick();
    expect(component.isLoading()).toBe(false);
  });

  it('should set isLoading to false even when postStatus rejects', async () => {
    worklogServiceMock.postStatus.mockRejectedValue(new Error('Server error'));
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
    await component.handleClick();
    expect(component.isLoading()).toBe(false);
    expect(component.failed()).toBe(true);
    await component.refresh();
    expect(component.failed()).toBe(false);
  });

  it('should return correct greeting for morning hours', () => {
    vi.setSystemTime(new Date('2024-01-01T08:00:00'));
    component.currentTime.set(new Date());
    expect(component.greeting()).toBe('morning');
    vi.useRealTimers();
  });

  it('should return correct greeting for afternoon hours', () => {
    vi.setSystemTime(new Date('2024-01-01T14:00:00'));
    component.currentTime.set(new Date());
    expect(component.greeting()).toBe('afternoon');
    vi.useRealTimers();
  });

  it('should return correct greeting for evening hours', () => {
    vi.setSystemTime(new Date('2024-01-01T20:00:00'));
    component.currentTime.set(new Date());
    expect(component.greeting()).toBe('evening');
    vi.useRealTimers();
  });

  it('should clear intervals on destroy', () => {
    fixture.detectChanges();
    const clearIntervalSpy = vi.spyOn(globalThis, 'clearInterval');
    component.ngOnDestroy();
    expect(clearIntervalSpy).toHaveBeenCalled();
    clearIntervalSpy.mockRestore();
  });
});
