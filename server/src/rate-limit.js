import { isIP } from "node:net";

const WINDOW_MS = 60000;
const MAX_CLIENTS = 10000;

// Counts requests per client address in windows of one minute. Addresses are kept only in memory; never log or
// store them.
export class ClientLimiter {
  constructor(limit, clock = Date.now) {
    this.limit = limit;
    this.clock = clock;
    // In the order in which the windows started.
    this.windows = new Map();
  }

  // Counts one request. Returns 0 if it is within the limit, and otherwise the number of seconds to wait.
  take(client) {
    const now = this.clock();
    let entry = this.windows.get(client);
    if (!entry || isOver(entry, now)) {
      this.windows.delete(client);
      this.makeRoom(now);
      entry = { start: now, count: 0 };
      this.windows.set(client, entry);
    }
    if (entry.count >= this.limit) return Math.max(1, Math.ceil((entry.start + WINDOW_MS - now) / 1000));
    entry.count++;
    return 0;
  }

  // Forgets every window that is over and, if there are still too many, the oldest ones.
  makeRoom(now) {
    for (const [client, entry] of this.windows) {
      if (!isOver(entry, now) && this.windows.size < MAX_CLIENTS) return;
      this.windows.delete(client);
    }
  }
}

// Also true if the clock was set back.
function isOver({ start }, now) {
  return now < start || now - start >= WINDOW_MS;
}

// Returns what counts as one client: an IPv4 address, or the /64 network of an IPv6 address. Anything else, which
// only a misconfigured proxy can send, counts as one client together.
export function clientOf(address = "") {
  const ip = address.split("%")[0];
  if (isIP(ip) === 4) return ip;
  if (isIP(ip) !== 6) return "unknown";
  // The URL parser writes every form of an address in the same way, with "::" for zeros and without dots.
  const [head, tail] = new URL(`http://[${ip}]`).hostname.slice(1, -1).split("::");
  const left = head ? head.split(":") : [];
  const right = tail ? tail.split(":") : [];
  const groups = [...left, ...Array(8 - left.length - right.length).fill("0"), ...right];
  if (groups.slice(0, 5).every(group => group === "0") && groups[5] === "ffff") {
    return groups.slice(6).flatMap(group => {
      const value = parseInt(group, 16);
      return [value >>> 8, value & 255];
    }).join(".");
  }
  return `${groups.slice(0, 4).join(":")}::/64`;
}
