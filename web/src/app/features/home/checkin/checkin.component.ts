import {
  ChangeDetectionStrategy,
  Component,
  signal,
  computed,
  inject,
  OnInit,
  OnDestroy,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { NgIcon } from '@ng-icons/core';
import { format, getHours } from 'date-fns';
import { WorklogService } from '@/core/services/worklog.service';
import { ZardButtonComponent } from '@/shared/components/button';
import { StatusResponse } from '@/core/models/worklog.model';

@Component({
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'app-checkin',
  host: { '(window:focus)': 'refresh()' },
  imports: [RouterLink, ZardButtonComponent, NgIcon],
  templateUrl: './checkin.component.html',
})
export class CheckinComponent implements OnInit, OnDestroy {
  private worklogService = inject(WorklogService);

  model = signal<StatusResponse | null>(null);
  failed = signal(false);
  private revision = 0;
  private polling = false;
  currentTime = signal(new Date());
  isLoading = signal(false);

  private timeInterval?: ReturnType<typeof setInterval>;
  private balanceInterval?: ReturnType<typeof setInterval>;

  readonly greeting = computed(() => {
    const hour = getHours(this.currentTime());
    if (hour < 12) return 'morning';
    if (hour < 18) return 'afternoon';
    return 'evening';
  });

  readonly formattedTime = computed(() =>
    format(this.currentTime(), 'EEE, d MMM · HH:mm:ss'),
  );

  ngOnInit(): void {
    this.timeInterval = setInterval(() => {
      const now = new Date();
      if (now.toDateString() !== this.currentTime().toDateString())
        void this.refresh();
      this.currentTime.set(now);
    }, 1000);

    this.refresh();
    this.balanceInterval = setInterval(() => this.refresh(), 10000);
  }

  ngOnDestroy(): void {
    if (this.timeInterval) clearInterval(this.timeInterval);
    if (this.balanceInterval) clearInterval(this.balanceInterval);
  }

  async refresh(): Promise<void> {
    if (this.isLoading() || this.polling) return;
    this.polling = true;
    const revision = this.revision;
    try {
      const status = await this.worklogService.getStatus();
      if (revision !== this.revision) return;
      this.model.set(status);
      this.failed.set(false);
    } catch {
      if (revision === this.revision) this.failed.set(true);
    } finally {
      this.polling = false;
    }
  }

  async handleClick(): Promise<void> {
    if (this.isLoading() || this.failed() || !this.model()) return;
    this.revision++;
    this.isLoading.set(true);
    try {
      this.model.set(await this.worklogService.postStatus());
    } catch {
      this.failed.set(true);
    } finally {
      this.isLoading.set(false);
    }
  }
}
