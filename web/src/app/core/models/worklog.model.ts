import { z } from 'zod';

export type EntryType = 'standard' | 'correction';
export type EventType = 'none' | 'vacation' | 'sick' | 'other' | 'holiday';
export type EventStatus = 'new' | 'approved';

export const statusResponseSchema = z.object({
  dashboard: z.object({
    asOf: z.string(),
    sessionStart: z.string().nullable(),
    expectedCheckout: z.string().nullable(),
    target: z.string(),
    remainingWork: z.string(),
    progress: z.number().int().min(0).max(100),
    pendingBreak: z.string(),
    deductedBreak: z.string(),
    overtimeBalance: z.string(),
    balanceThrough: z.string(),
    missingCheckout: z
      .object({
        date: z.string(),
        start: z.string(),
        dateCount: z.number().int().positive(),
      })
      .nullable(),
  }),
  checkedIn: z.boolean(),
  gross: z.string().nullable(),
  balance: z.string().nullable(),
});

export type StatusResponse = z.infer<typeof statusResponseSchema>;

export interface Entry {
  id?: number;
  type: EntryType;
  start?: Date;
  end?: Date;
  date?: Date;
  duration?: string;
}

export interface EntryDto {
  id?: number | null;
  type: EntryType;
  start?: string | null;
  end?: string | null;
  duration?: string | null;
  date?: string | null;
}

export interface DayDto {
  date: string;
  entries: EntryDto[] | null;
  gross: string | null;
  balance: string | null;
  workday: boolean;
}

export interface Workday {
  date: Date;
  entries: Entry[];
  gross: string;
  balance: string;
  workday: boolean;
}

export interface WorklogUpdateRequest {
  date: Date;
  entries: Entry[];
}

export interface EntryUpdateRequest {
  date: string | null;
  entries: EntryDto[];
}

export interface Event {
  id?: number;
  title: string;
  type: EventType;
  status: EventStatus;
  start: Date;
  end: Date;
  allDay: boolean;
}

export interface Stat {
  avgStart: number | null;
  avgEnd: number | null;
}

export interface StatViewModel {
  avgStart: string;
  avgEnd: string;
}

export interface WorklogSettings {
  workingHours: string;
  workingDays: boolean[];
  breakTime: string;
}

export interface WorklogSettingsDto {
  workingHours: string;
  workingDays: number;
  breakTime: string;
}
