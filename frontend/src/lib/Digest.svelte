<!-- The digest GUI (plan/11, Boris 2026-12-03): the window opens here, and
     Home goes to the dashboard. Each page is d2d's local view of one person,
     which the window's own asset server renders fresh on every load
     (cmd/rigwindow digest.go).

     The view polls /digest/<person>/stamp, the newest modification time of
     the files that page is made from, and reloads the frame when it moves,
     so a changed digest shows without a click.

     The frame is sandboxed with no permissions: d2d's page is static HTML
     with inline styles, and the response's CSP says the same. -->
<script lang="ts">
  import { onMount } from "svelte";

  const PEOPLE = [
    { id: "owner", label: "My digest" },
    { id: "mom", label: "Mom's space" },
  ] as const;
  type Person = (typeof PEOPLE)[number]["id"];

  // How often the sources are looked at; a stat of three small files.
  const POLL_MS = 4000;

  let person = $state<Person>("owner");
  let gen = $state(0);
  let loading = $state(true);
  let loadedAt = $state("");
  let stamp = "";

  function reload() {
    loading = true;
    gen += 1;
  }

  function pick(p: Person) {
    if (p === person) return;
    person = p;
    stamp = "";
    reload();
  }

  function onload() {
    loading = false;
    // 24 hours, never AM/PM (Boris, 2026-12-03).
    loadedAt = new Date().toLocaleTimeString("en-GB", {
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    });
  }

  async function poll() {
    const asked = person;
    try {
      const r = await fetch(`/digest/${asked}/stamp`, { cache: "no-store" });
      if (!r.ok || asked !== person) return;
      const s = (await r.text()).trim();
      if (stamp !== "" && s !== stamp && !loading) reload();
      stamp = s;
    } catch {
      // The window's own server; a failed poll is retried on the next tick.
    }
  }

  onMount(() => {
    void poll();
    const t = setInterval(() => void poll(), POLL_MS);
    return () => clearInterval(t);
  });
</script>

<div class="digest">
  <header class="head">
    <div class="tabs" role="tablist" aria-label="Whose digest">
      {#each PEOPLE as p (p.id)}
        <button
          role="tab"
          class="tab"
          class:on={p.id === person}
          aria-selected={p.id === person}
          onclick={() => pick(p.id)}>{p.label}</button
        >
      {/each}
    </div>
    <span class="sp"></span>
    <span class="dim"
      >{loading ? "Rendering…" : loadedAt ? `updated ${loadedAt}` : ""}</span
    >
  </header>
  {#key `${person}-${gen}`}
    <iframe
      title={PEOPLE.find((p) => p.id === person)?.label}
      src={`/digest/${person}/?g=${gen}`}
      sandbox=""
      {onload}
    ></iframe>
  {/key}
</div>

<style>
  .digest {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    padding: calc(1rem * var(--den)) 1.15rem 0;
    box-sizing: border-box;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 0.9rem;
    flex-wrap: wrap;
    margin-bottom: 0.6rem;
    flex: none;
  }
  .tabs {
    display: flex;
    gap: 0.3rem;
  }
  .tab {
    font: inherit;
    padding: 0.3rem 0.8rem;
    border-radius: 999px;
    border: 1px solid var(--line, rgba(127, 127, 127, 0.35));
    background: transparent;
    color: var(--fg);
    cursor: pointer;
  }
  .tab.on {
    background: var(--fg);
    color: var(--bg);
    border-color: var(--fg);
  }
  .dim {
    color: var(--fg-dim);
    font-size: var(--fs--1);
  }
  .sp {
    flex: 1;
  }
  iframe {
    flex: 1;
    min-height: 0;
    width: 100%;
    border: 0;
    border-radius: 10px 10px 0 0;
    background: #eef2f8;
  }
</style>
