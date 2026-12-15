// Poller health, fetched once and shared by everything that shows it.

import { fetchHealth } from './api';
import type { Health } from './types';

const REFRESH_MS = 15_000;

class HealthMonitor {
  health: Health | null = $state(null);
  /** The server did not answer the last request. */
  unreachable = $state(false);
  /** When health was last refreshed, for showing how long ago things were. */
  now = $state(Date.now());

  private users = 0;
  private timer: ReturnType<typeof setInterval> | undefined;

  private async refresh() {
    try {
      this.health = await fetchHealth();
      this.unreachable = false;
    } catch {
      this.unreachable = true;
    }
    this.now = Date.now();
  }

  /** Starts refreshing. Returns a function that stops it again. */
  watch(): () => void {
    if (this.users++ === 0) {
      this.refresh();
      this.timer = setInterval(() => this.refresh(), REFRESH_MS);
    }
    return () => {
      if (--this.users === 0 && this.timer) {
        clearInterval(this.timer);
        this.timer = undefined;
      }
    };
  }
}

export const healthMonitor = new HealthMonitor();
