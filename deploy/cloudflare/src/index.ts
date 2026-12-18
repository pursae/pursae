// Pursae on Cloudflare Containers (docs/developer/getting-started/deploy.md#cloudflare).
//
// Every request goes to one Durable Object, which runs one Pursae container: SQLite allows one writer,
// and Litestream (in the image) keeps the database file in R2. The container's disk is empty at every
// start; the image restores the database from R2 before Pursae listens, and uploads go to R2 through
// Pursae CDN.
//
// The Durable Object stops the container itself after SLEEP_AFTER_MINUTES without a request: SIGTERM
// first, so Litestream sends the last writes to R2, and only then destroy(). The platform's own
// inactivity timeout is set later than that, as a backstop.
import { DurableObject } from "cloudflare:workers";

const PORT = 8080;
// SIGTERM → exit. Pursae's own shutdown can take 35 s at worst (10 s of requests, 10 s of jobs, then the
// background writers and the database), and Litestream sends the last writes to R2 only after that.
const STOP_GRACE_MS = 75_000;
const READY_TIMEOUT_MS = 90_000; // database restore + migrations on a cold start
const MAX_INACTIVITY_MS = 6 * 60 * 60 * 1000;
const INSTANCE_TYPES = ["lite", "basic", "standard-1", "standard-2", "standard-3", "standard-4"] as const;
type InstanceType = (typeof INSTANCE_TYPES)[number];

// Values of the Worker passed on to the container's environment when they are set.
const CONTAINER_ENV = [
  "PURSAE_SETUP_TOKEN",
  "PURSAE_SITE_URL",
  "DATABASE_URL",
  "R2_ACCOUNT_ID",
  "R2_BUCKET",
  "R2_ACCESS_KEY_ID",
  "R2_SECRET_ACCESS_KEY",
  "R2_ENDPOINT",
  "PURSAE_R2_DB_PATH",
  "PURSAE_R2_MEDIA_PREFIX",
  "PURSAE_CDN_SETTINGS",
  "PURSAE_SMTP_HOST",
  "PURSAE_SMTP_PORT",
  "PURSAE_SMTP_USER",
  "PURSAE_SMTP_PASS",
  "PURSAE_MAIL_FROM",
] as const;

type Settings = { SLEEP_AFTER_MINUTES?: string; INSTANCE_TYPE?: string } & Partial<
  Record<(typeof CONTAINER_ENV)[number], string>
>;

interface Env extends Settings {
  PURSAE: DurableObjectNamespace<Pursae>;
}

export class Pursae extends DurableObject<Env> {
  private starting: Promise<void> | undefined;
  // stopping is the graceful stop in progress: a request that comes meanwhile waits for it and then
  // starts a new container, instead of being sent to the one that is shutting down.
  private stopping: Promise<void> | undefined;
  // imageChecked: this instance of the Durable Object has compared the running container's image with
  // the deployed one (a deploy restarts the Durable Object, not the container).
  private imageChecked = false;

  async fetch(request: Request): Promise<Response> {
    await this.touch();
    try {
      this.starting ??= this.start().finally(() => {
        this.starting = undefined;
      });
      await this.starting;
    } catch (err) {
      console.error("pursae: container did not start", err);
      return new Response("The site is starting or could not start. Try again in a moment.\n", {
        status: 503,
        headers: { "Retry-After": "5", "Content-Type": "text/plain; charset=utf-8" },
      });
    }
    return this.container().getTcpPort(PORT).fetch(forwarded(request));
  }

  // alarm stops an idle container gracefully.
  async alarm(): Promise<void> {
    const last = (await this.ctx.storage.get<number>("last")) ?? 0;
    const idle = Date.now() - last;
    if (idle < this.sleepAfterMs()) {
      await this.ctx.storage.setAlarm(last + this.sleepAfterMs());
      return;
    }
    await this.stop();
  }

  private container(): Container {
    const c = this.ctx.container;
    if (!c) throw new Error("no container is attached to this Durable Object (wrangler.jsonc exports)");
    return c;
  }

  private sleepAfterMs(): number {
    const min = Number(this.env.SLEEP_AFTER_MINUTES ?? "30");
    return Math.min(Math.max(Number.isFinite(min) && min > 0 ? min : 30, 1), 360) * 60_000;
  }

  // touch records the request and keeps the stop alarm at most one idle period ahead (an alarm set
  // under a longer SLEEP_AFTER_MINUTES is brought forward; alarm() moves it on while requests come).
  private async touch(): Promise<void> {
    const now = Date.now();
    const due = now + this.sleepAfterMs();
    await this.ctx.storage.put("last", now);
    const alarm = await this.ctx.storage.getAlarm();
    if (alarm === null || alarm > due) await this.ctx.storage.setAlarm(due);
  }

  private instanceType(): InstanceType {
    const t = this.env.INSTANCE_TYPE ?? "basic";
    return (INSTANCE_TYPES as readonly string[]).includes(t) ? (t as InstanceType) : "basic";
  }

  private async start(): Promise<void> {
    const c = this.container();
    if (this.stopping) await this.stopping;
    if (c.running && !this.imageChecked) {
      // A deploy leaves the running container on the old image: restart it on the new one.
      const info = await c.inspect();
      if (info && info.image !== c.images.pursae) {
        console.log("pursae: a new image was deployed; restarting the container");
        await this.stop();
      }
    }
    this.imageChecked = true;
    if (!c.running) this.launch(c);
    await c.setInactivityTimeout(Math.min(this.sleepAfterMs() + 10 * 60_000, MAX_INACTIVITY_MS));
    const port = c.getTcpPort(PORT);
    const deadline = Date.now() + READY_TIMEOUT_MS;
    let relaunched = false;
    while (Date.now() < deadline) {
      if (!c.running) {
        // It exited before answering (a stop that was ending, a crash on start): start it once more.
        if (relaunched) throw new Error("the container exited before Pursae answered");
        relaunched = true;
        this.launch(c);
      }
      try {
        const r = await port.fetch("http://container/healthz", { signal: AbortSignal.timeout(2000) });
        await r.body?.cancel();
        if (r.ok) return;
      } catch {
        // not listening yet
      }
      await scheduler.wait(250);
    }
    throw new Error(`Pursae did not answer on port ${PORT} within ${READY_TIMEOUT_MS / 1000}s`);
  }

  private launch(c: Container): void {
    const env: Record<string, string> = {};
    for (const k of CONTAINER_ENV) {
      const v = this.env[k];
      if (typeof v === "string" && v !== "") env[k] = v;
    }
    c.start({
      image: c.images.pursae,
      instance: this.instanceType(),
      enableInternet: true, // the marketplace, mail, payment providers, R2
      env,
    });
  }

  private stop(): Promise<void> {
    this.stopping ??= this.stopNow().finally(() => {
      this.stopping = undefined;
    });
    return this.stopping;
  }

  private async stopNow(): Promise<void> {
    const c = this.container();
    if (!c.running) return;
    console.log("pursae: stopping the container (SIGTERM)");
    const exited = c.monitor().then(
      () => true,
      () => true,
    );
    c.signal(15);
    const timeout = scheduler.wait(STOP_GRACE_MS).then(() => false);
    if (!(await Promise.race([exited, timeout]))) {
      console.warn("pursae: no exit within the grace period; destroying the container");
      await c.destroy();
    }
  }
}

// forwarded is the visitor's request as the container receives it: plain HTTP on its port, the
// original Host kept (Pursae builds links from it), the scheme and the visitor's address in the
// X-Forwarded-* headers (the image trusts them: only this Worker reaches the container).
function forwarded(request: Request): Request {
  const url = new URL(request.url);
  const proto = url.protocol.replace(":", "");
  url.protocol = "http:";
  const r = new Request(url, request);
  r.headers.set("X-Forwarded-Proto", proto);
  r.headers.set("X-Forwarded-Host", new URL(request.url).host);
  const ip = request.headers.get("CF-Connecting-IP");
  if (ip) r.headers.set("X-Forwarded-For", ip);
  return r;
}

export default {
  fetch(request: Request, env: Env): Promise<Response> {
    return env.PURSAE.getByName("pursae").fetch(request);
  },
} satisfies ExportedHandler<Env>;
