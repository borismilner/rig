<!-- The digest GUI (plan/11, Boris 2026-12-03): the window opens here, and
     Home goes to the dashboard. The page is d2d's local view, which the
     window's own asset server renders fresh on every load (cmd/rigwindow
     digest.go), so "Read again" is a reload of the frame and nothing more.

     The frame is sandboxed with no permissions: d2d's page is static HTML
     with inline styles, and the response's CSP says the same. -->
<script lang="ts">
  let gen = $state(0);
  let loading = $state(true);
  let loadedAt = $state("");

  function reload() {
    loading = true;
    gen += 1;
  }

  function onload() {
    loading = false;
    loadedAt = new Date().toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
    });
  }
</script>

<div class="digest">
  <header class="head">
    <span class="sp"></span>
    {#if loadedAt && !loading}<span class="dim">rendered {loadedAt}</span>{/if}
    <button class="act" onclick={reload} disabled={loading}
      >{loading ? "Rendering…" : "Read again"}</button
    >
  </header>
  {#key gen}
    <iframe
      title="My digest"
      src={`/digest/?g=${gen}`}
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
    align-items: baseline;
    gap: 0.9rem;
    flex-wrap: wrap;
    margin-bottom: 0.6rem;
    flex: none;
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
