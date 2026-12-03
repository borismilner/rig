<!-- The shell, and its top level is DASHBOARD-OR-GUI.

     ⛔ BORIS, 2026-09-17, twice in one afternoon, and the second correction
     supersedes part of the first (section 11, requirements 6 replaced, 10, 11,
     13, 16, 17):

       "I think the main GUI show show a general-purpose dashboard with all the
        most important information we'll define in the future. Choosing a
        registered program we'll see the GUI of that program but we can always
        go back to the main dashboard from all places conveniently. [...]
        `rig` settings is a separate GUI and can be accessed both from a
        dedicated GUI button and from the system-tray."

       "Maybe the things that can be selected from the left are not only the
        different programs but we can generalize it into different GUIs. So a
        GUI can be a GUI of a program but it could also be a GUI of some
        internal `rig` functionality like project management and things like
        that. I'd also like these selectables on the left to have icons and
        maybe colors so that they are easily distinguishable."

     So the rail lists GUIs; a GUI is either an internal rig capability's or a
     registered program's; the dashboard is a destination rather than the empty
     state before one is picked; and settings is neither a tab nor a pane.

     ⛔ TWO SHAPES THAT WERE BUILT TODAY AND ARE SUPERSEDED, recorded so nobody
     rebuilds them: a tab bar across the top of the shell, and a rig entry in
     the rail pretending to be a registered program. Requirement 16 retired the
     second and requirement 6 retired the first. The tabs are now inside the
     project/case GUI, one per project or case.

     Nothing here is mocked: an empty rail means an empty registry, and a rail
     that cannot be read says so in the strip. -->
<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import * as RigService from "../bindings/github.com/borismilner/rig/cmd/rigwindow/rigservice.js";
  import type {
    Deployment,
    Guidelines as GuidelinesData,
    Health,
    CardList,
    Note,
    NoteList,
    Program,
    Running,
  } from "../bindings/github.com/borismilner/rig/cmd/rigwindow/models.js";
  import { applyTheme, preferredMode, watchMode } from "./lib/theme";
  import type { Mode } from "./lib/theme";
  import Rail from "./lib/Rail.svelte";
  import type { RailEntry } from "./lib/Rail.svelte";
  import ContextBar from "./lib/ContextBar.svelte";
  import Pane from "./lib/Pane.svelte";
  import StatusStrip from "./lib/StatusStrip.svelte";
  import Settings from "./lib/Settings.svelte";
  import Dashboard from "./lib/Dashboard.svelte";
  import Digest from "./lib/Digest.svelte";
  import type { MainTab } from "./lib/Dashboard.svelte";
  import ProgramCard from "./lib/ProgramCard.svelte";
  import { INTERNAL_GUIS, internalGui } from "./lib/guis";
  import { programGlyph, programIcon } from "./lib/icons";
  import {
    PROGRAMS,
    BUILD,
    DEPLOYMENT,
    RUNNING,
    CAPABILITIES,
    GUIDELINES,
    NOTES,
    NOTES_NOW,
    BOARD,
  } from "./lib/fixtures";
  import NoteCard from "./lib/NoteCard.svelte";
  import { waiting } from "./lib/notes";
  import Capabilities from "./lib/Capabilities.svelte";
  import Guidelines from "./lib/Guidelines.svelte";

  /* ── the fixtures, and none of them is a mock of the product path ────────
   *
   * The contrast gate is why they exist: a browser cannot reach the Wails
   * runtime, so an audited page has an empty rail, no brief and no panel
   * content, and every pass measures zero. This project has already shipped
   * that as a clean run. Each flag seeds one surface the gate could not
   * otherwise reach; the runtime is present in the real window and none of
   * these is on unless it is asked for in the URL.
   *
   *   ?fixture=1        the rail and a generated detail pane
   *   ?pane=1           a program's own pane, and its unserved state
   *   ?settings=1       the settings panel over a seeded rail
   *   ?dash=1           the dashboard, which is the default destination
   *   ?caps=1           the Capabilities panel, seeded
   *   ?guide=1          the Guidelines GUI, seeded, with shelf marked
   *   ?notes=1          the notifications panel and Needs you, seeded,
   *                     on a fixed clock; answering changes only the page
   *   &note=<id>        that notification's card open
   *   ?board=1          Main's Board tab, seeded, on the same fixed clock;
   *                     a button press changes only the page
   *   ?card=<id>        a program's card open over the dashboard, and
   *   &tab=<name>       which of its tabs
   *
   * ⛔ `?gui=projects`, `?gui=cases`, `?gui=spec` and `?gui=decisions` WERE
   * HERE AND ARE GONE. They seeded the project and case GUI, which left this
   * window at plan/50 move 7 and is now docket's own pane. `make
   * contrast-window` still names three of them; the Makefile is not this
   * seat's to edit and the lines are reported rather than deleted here.
   */
  const params = new URLSearchParams(location.search);
  // ?pane=down is the same page with the program not running (section 54's
  // `down`), so the gate measures the Start state as well as the unserved one.
  const paneDown = params.get("pane") === "down";
  const paneFixture = params.get("pane") === "1" || paneDown;
  const settingsFixture = params.get("settings") === "1";
  const cardFixture = params.get("card");
  const capsFixture = params.get("caps") === "1";
  const guideFixture = params.get("guide") === "1";
  const notesFixture = params.get("notes") === "1";
  const boardFixture = params.get("board") === "1";
  const dashFixture =
    params.get("dash") === "1" || !!cardFixture || notesFixture || boardFixture;
  const railFixture = params.get("fixture") === "1";
  const fixture =
    railFixture ||
    paneFixture ||
    settingsFixture ||
    dashFixture ||
    capsFixture ||
    guideFixture;

  let programs: Program[] = $state(
    !fixture
      ? []
      : paneDown
        ? PROGRAMS.map((p) => (p.id === "quarry" ? { ...p, down: true } : p))
        : PROGRAMS,
  );
  // What each supervised program is doing, from rig.health. Empty for an
  // estate that supervises nothing, and the card says so.
  let running: Running[] = $state(fixture ? RUNNING : []);
  let health: Health = $state(
    fixture
      ? {
          connected: true,
          socket: "/run/user/1000/rig/rigd.sock",
          detail: "",
          programs: PROGRAMS.length,
        }
      : { connected: false, socket: "", detail: "", programs: 0 },
  );
  let build: Record<string, string> | null = $state(fixture ? BUILD : null);
  // What is running, artefact by artefact. Read once beside Build, for the
  // same reason: it does not change while the window is open, and a poll would
  // be asking the daemon a question whose answer only a redeploy can move.
  let deployment: Deployment | null = $state(fixture ? DEPLOYMENT : null);

  // WHERE YOU ARE, as two pieces rather than one. `atHome` is not
  // `selected === null`: the dashboard is a destination in its own right, and
  // leaving a GUI for it must not forget which GUI you were in.
  // The real window opens on the digest (plan/11, Boris 2026-12-03); the
  // dashboard is Home. A fixture keeps the landing its gate was written for.
  let atHome = $state(
    fixture && !(paneFixture || railFixture || capsFixture || guideFixture),
  );
  let selected: string | null = $state(
    capsFixture
      ? "capabilities"
      : guideFixture
        ? "guidelines"
        : paneFixture
          ? "quarry"
          : fixture
            ? "graft"
            : "digest",
  );
  let lastRead = $state(fixture ? "09:53:41" : "");

  // rig.guidelines (plan/55 requirement 29), shared by Main's Programs table
  // and the Guidelines GUI. Read again only when the set of programs or a
  // version changes, never on the poll: each read opens every program's
  // binary for its build info, and section 17 budgets the daemon's work.
  let guide: GuidelinesData | null = $state(fixture ? GUIDELINES : null);
  let guideError = $state("");
  let guideLoading = $state(false);
  // The program Main's table sent you to the Guidelines GUI for.
  let guideFocus: string | null = $state(guideFixture ? "graft" : null);
  // null until the first read, so an estate with no programs still reads.
  let guideKey: string | null = null;

  async function loadGuide() {
    guideLoading = true;
    try {
      guide = await RigService.Guidelines();
      guideError = "";
    } catch (e) {
      guide = null;
      guideError = String(e);
    } finally {
      guideLoading = false;
    }
  }

  function openGuide(id: string | null) {
    pick("guidelines");
    guideFocus = id;
  }

  // The notifications panel, Needs you and the card (plan/55 requirements 7
  // to 9, 23 to 26). Read whole on every change rig reports through the
  // "rig:notifications" event, never on the poll. Search and source live
  // here so the card's "Only X's notifications" can set the source.
  let notes: NoteList | null = $state(
    notesFixture
      ? structuredClone(NOTES)
      : fixture
        ? { notes: [], keepDays: 7, keepFrom: "default", evicted: 0 }
        : null,
  );
  let notesError = $state("");
  let noteQ = $state("");
  let noteSrc = $state("");
  // By id, so a fresh read updates the open card instead of closing it.
  let noteFor: string | null = $state(params.get("note"));
  let noteOpen: Note | null = $derived(
    noteFor ? (notes?.notes.find((n) => n.id === noteFor) ?? null) : null,
  );
  // Main opens on Needs you only from the first read, never later: a
  // question arriving must not move the page under his hand.
  let notesRead = false;

  async function loadNotes() {
    try {
      notes = await RigService.Notifications();
      notesError = "";
    } catch (e) {
      notes = null;
      notesError = String(e);
    }
    if (!notesRead) {
      notesRead = true;
      if (notes?.notes.some(waiting)) mainTab = "needs";
    }
  }

  // The board (plan/55 requirements 2, 3, 27). Read whole on every
  // "rig:board", which the Go side sends on each panel.changed; the source
  // tab and the search live here so a trip to a GUI comes back to them.
  let board: CardList | null = $state(
    boardFixture
      ? structuredClone(BOARD)
      : fixture
        ? { cards: [], omitted: 0, missing: false }
        : null,
  );
  let boardError = $state("");
  let boardSrc = $state("");
  let boardQ = $state("");

  async function loadBoard() {
    try {
      board = await RigService.Board();
      boardError = "";
    } catch (e) {
      board = null;
      boardError = String(e);
    }
  }

  async function pressCard(card: string, action: string) {
    if (boardFixture) {
      // The fixture has no owner to tell; the card says it heard.
      const c = board?.cards.find((x) => x.id === card);
      if (c) c.status = `${action}: sent`;
      return;
    }
    await RigService.Press(card, action);
  }

  // Requirement 25: the tray was clicked while something waits. Whatever
  // is open gives way, because he came for Needs you.
  async function takeNeeds() {
    if (!(await RigService.TakeNeeds())) return;
    settingsOpen = false;
    cardFor = null;
    noteFor = null;
    atHome = true;
    mainTab = "needs";
  }

  // plan/11 requirement 5: a program brought its own pane forward (the
  // tray's "pane <id>"). Whatever is open gives way, as for Needs you.
  async function takePane() {
    const id = await RigService.TakePane();
    if (!id) return;
    settingsOpen = false;
    cardFor = null;
    noteFor = null;
    pick(id);
  }

  async function answerNote(
    id: string,
    reply: string,
    text: string,
    dismissed: boolean,
  ) {
    if (notesFixture) {
      // The fixture has no rig to tell; it shows what the page does after.
      const n = notes?.notes.find((x) => x.id === id);
      if (n)
        n.answer = {
          reply,
          text,
          dismissed,
          by: "window",
          at: new Date(NOTES_NOW).toISOString(),
        };
      return;
    }
    await RigService.Answer(id, reply, text, dismissed);
    await loadNotes();
  }

  // Held rather than only applied, because the pane has to push the token set
  // into a program's own page and a mode change has to reach it too. One
  // source: this is the same mode applyTheme is called with.
  let mode: Mode = $state(preferredMode());

  // M1a step 5, and now requirement 13's second door. Opened with "," and from
  // the rail's gear, closed with Esc or its own button. The keyboard path was
  // never the problem; what was missing was the control, and the rail is where
  // the room was found.
  let settingsOpen = $state(settingsFixture);

  // Main's inner tab, held here so a trip to a GUI comes back to it.
  let mainTab: MainTab = $state(
    boardFixture
      ? "board"
      : notesFixture && NOTES.notes.some(waiting)
        ? "needs"
        : "programs",
  );
  // The program whose card is open (plan/55, requirement 42), and the tab
  // it opened on. One card at a time: it is modal.
  let cardFor: string | null = $state(cardFixture);
  const cardTabFixture = params.get("tab") as
    "overview" | "settings" | "commands" | "activity" | null;
  let cardProgram = $derived(
    cardFor ? (programs.find((p) => p.id === cardFor) ?? null) : null,
  );
  // Bumped whenever the live theme changes, so Pane re-pushes the token set to
  // every program. Without it the window changes colour and the panes keep the
  // set they were handed, which is the one bug a shell-wide theme must not
  // have.
  let themeGen = $state(0);

  let gui = $derived(atHome ? null : internalGui(selected));
  let current = $derived(
    gui ? null : (programs.find((p) => p.id === selected) ?? null),
  );

  /* ⛔ THE OWNED HUE, AND IT IS SET HERE RATHER THAN THROUGH applyTheme.
   *
   * Section 11: "The owned hue is the only saturated colour on screen while
   * you are in it. A host that wears the colour of whatever it is holding."
   * theme.ts's applyWith hard-codes --hue to --fg and the settings panel calls
   * it on every apply and every mode change, so routing an owned hue through
   * applyTheme(mode, hue) would be silently reset the first time anyone
   * touched settings. Set on the shell's own element, these inherit to
   * everything inside it - and the settings dialog is a SIBLING of .shell, so
   * it stays achromatic and theme.ts is untouched.
   *
   * A PROGRAM NEVER GETS ONE. rigv1.Identity carries no hue (requirement 17's
   * own table), so a program's GUI leaves the shell achromatic - which is the
   * documented default rather than a gap, and is not faked from its id.
   */
  let shellHue = $derived(
    gui ? `--hue: var(--h-${gui.hue}); --ohue: var(--o-${gui.hue})` : "",
  );

  // Internal GUIs first, then programs that declared an actual pane, in the
  // registry's order. Information-only programs stay together in Main's
  // Programs view instead of each taking a dead-end rail entry.
  let entries: RailEntry[] = $derived([
    ...INTERNAL_GUIS.map((g) => ({
      id: g.id,
      title: g.title,
      glyph: "",
      icon: g.icon,
      hue: g.hue,
    })),
    ...programs
      .filter((p) => !!p.paneUrl)
      .map((p) => ({
        id: p.id,
        title: `${p.name || p.id} ${p.version}`,
        glyph: programGlyph(p.icon, p.id),
        art: programIcon(p.icon) ?? undefined,
      })),
  ]);

  function goHome() {
    atHome = true;
  }

  function pick(id: string) {
    atHome = false;
    selected = id;
    // A focus belongs to the trip from Main's table that set it.
    guideFocus = null;
  }

  async function refresh() {
    // Health is the one call that must not throw its way out of here: if it
    // does, every later line is skipped and the shell sits in its initial
    // state, which looks exactly like "still loading" and says nothing.
    let h: Health;
    try {
      h = await RigService.Health();
    } catch (e) {
      programs = [];
      running = [];
      if (!internalGui(selected)) selected = null;
      health = {
        connected: false,
        socket: health.socket,
        detail: `the window could not reach its own service: ${String(e)}`,
        programs: 0,
      };
      lastRead = stamp();
      return;
    }
    health = h;

    if (!h.connected) {
      // Not clearing the rail would leave the last good read on screen looking
      // live, which is the failure mode a status strip cannot rescue. An
      // internal GUI stays: it is this shell's, not the registry's, so a dead
      // daemon does not remove it - what it removes is the data behind it,
      // which that GUI reports for itself.
      programs = [];
      running = [];
      // A daemon that comes back may be a new build with new rules.
      guideKey = null;
      if (!internalGui(selected)) selected = null;
      lastRead = stamp();
      return;
    }

    try {
      programs = (await RigService.Programs()) ?? [];
    } catch (e) {
      programs = [];
      health = { ...h, connected: false, detail: String(e) };
    }
    running = (await RigService.Supervision()) ?? [];

    const key = programs.map((p) => `${p.id}@${p.version}`).join(" ");
    if (key !== guideKey) {
      guideKey = key;
      void loadGuide();
    }

    // A selection survives a refresh unless the program it names has gone.
    // Falling back to the dashboard rather than to another program: picking
    // one on a person's behalf is the rail re-ordering under their hand by
    // another route.
    if (
      selected &&
      !internalGui(selected) &&
      !programs.some((p) => p.id === selected)
    ) {
      selected = null;
      atHome = true;
    }
    // Same for the card: a program that left takes its card with it, and
    // the card must not reappear by itself if the program registers again.
    if (cardFor && !programs.some((p) => p.id === cardFor)) cardFor = null;
    lastRead = stamp();
  }

  function stamp(): string {
    return new Date().toLocaleTimeString([], { hourCycle: "h23" });
  }

  // A poll, and it is a stopgap with a date on it rather than a design.
  // Section 5h's event stream lands at M4 with config.changed as its first
  // kind, and the registry changing is exactly the second kind; until then the
  // rail would otherwise not notice a program registering. It stops while the
  // window is hidden, because section 17 budgets the daemon's wakeups and a
  // background window has no business costing any.
  //
  // ⛔ IT COVERS THE REGISTRY AND NOTHING ELSE. The project and case records
  // are NOT polled: requirement 8 is deferred by his own ruling, and extending
  // this timer to that data would be the poll-behind-an-event-API trap section
  // 11 names by name.
  const POLL_MS = 3000;
  let timer: ReturnType<typeof setInterval> | undefined;

  function startPolling() {
    if (timer !== undefined) return;
    timer = setInterval(refresh, POLL_MS);
  }

  function stopPolling() {
    if (timer === undefined) return;
    clearInterval(timer);
    timer = undefined;
  }

  function onvisibility() {
    if (document.hidden) {
      stopPolling();
    } else {
      void refresh();
      void loadNotes();
      void loadBoard();
      startPolling();
    }
  }

  function onkeydown(e: KeyboardEvent) {
    // The card is a modal dialog and closes itself on Esc; the shell must
    // not also take that keystroke as "go home".
    // noteOpen and not noteFor: a note that left the list takes its card
    // with it, and a stale id must not hold the keyboard.
    if (cardFor || noteOpen) return;
    if (e.key === "Escape") {
      // Settings first: it is the thing most recently opened, and Esc closing
      // the panel is the path M1a step 5 shipped.
      if (settingsOpen) {
        settingsOpen = false;
        return;
      }
      // ⛔ THE SECOND DOOR HOME, AND IT IS NOT THE LOAD-BEARING ONE. While a
      // program's own page has the keyboard this handler never fires - a
      // cross-origin frame does not forward keystrokes to its parent, the same
      // boundary section 11 records for :focus-within. The rail's home mark is
      // the way back that cannot be taken away; this is the convenience.
      if (!atHome) {
        goHome();
        return;
      }
    }
    // A single-letter shortcut must not fire while the panel has the keyboard:
    // "r" inside a settings field would refresh the rail mid-edit.
    if (settingsOpen) return;
    // Nor while any text control has it.
    const t = e.target as HTMLElement | null;
    if (t && /^(INPUT|SELECT|TEXTAREA)$/.test(t.tagName)) return;
    if (e.key === "," && !e.ctrlKey && !e.metaKey && !e.altKey) {
      settingsOpen = true;
      return;
    }
    if (e.key === "r" && !e.ctrlKey && !e.metaKey && !e.altKey) void refresh();
  }

  onMount(() => {
    applyTheme(mode);
    const unwatch = watchMode((m) => {
      mode = m;
      applyTheme(m);
    });
    if (fixture) {
      // Nothing to poll and nothing to read: the point is a page that holds
      // still, and a failing read would empty the rail mid-measurement.
      return unwatch;
    }
    void refresh();
    void loadNotes();
    const unnotes = Events.On("rig:notifications", () => void loadNotes());
    void loadBoard();
    const unboard = Events.On("rig:board", () => void loadBoard());
    void takeNeeds();
    const unneeds = Events.On("rig:needs", () => void takeNeeds());
    void takePane();
    const unpane = Events.On("rig:pane", () => void takePane());
    RigService.Build()
      .then((b) => (build = b as Record<string, string>))
      .catch(() => (build = null));
    RigService.Deployment()
      .then((d) => (deployment = d))
      .catch(() => (deployment = null));
    startPolling();
    document.addEventListener("visibilitychange", onvisibility);
    return () => {
      stopPolling();
      unwatch();
      unnotes();
      unboard();
      unneeds();
      unpane();
      document.removeEventListener("visibilitychange", onvisibility);
    };
  });
</script>

<svelte:window on:keydown={onkeydown} />

<div class="shell" style={shellHue}>
  <Rail
    {entries}
    {selected}
    {atHome}
    onselect={pick}
    onhome={goHome}
    onsettings={() => (settingsOpen = true)}
  />

  <div class="main">
    <ContextBar
      {atHome}
      {gui}
      program={current}
      programCount={programs.length}
      connected={health.connected}
      oninfo={(id) => (cardFor = id)}
    />

    {#if atHome}
      <div class="pane bleed">
        <Dashboard
          {health}
          {programs}
          {running}
          {build}
          {lastRead}
          {deployment}
          bind:tab={mainTab}
          onopen={(id) => (cardFor = id)}
          {guide}
          onguide={openGuide}
          {notes}
          {notesError}
          bind:noteQ
          bind:noteSrc
          onnote={(n) => (noteFor = n.id)}
          onanswer={answerNote}
          {board}
          {boardError}
          bind:boardSrc
          bind:boardQ
          onpress={pressCard}
          now={notesFixture || boardFixture ? NOTES_NOW : undefined}
        />
      </div>
    {:else if gui?.id === "digest"}
      <div class="pane bleed">
        <Digest />
      </div>
    {:else if gui?.id === "capabilities"}
      <!-- An internal GUI draws its own layout and owns its scroll
           (section 11 requirement 18), so the pane hands it the area. -->
      <div class="pane bleed">
        <Capabilities
          fixture={capsFixture ? CAPABILITIES : null}
          connected={health.connected}
        />
      </div>
    {:else if gui?.id === "guidelines"}
      <div class="pane bleed">
        <Guidelines
          {guide}
          loadError={guideError}
          loading={guideLoading}
          connected={health.connected}
          {programs}
          focus={guideFocus}
          onreload={fixture ? undefined : loadGuide}
        />
      </div>
    {:else}
      <Pane
        program={current}
        {programs}
        detail={health.detail}
        connected={health.connected}
        {mode}
        {themeGen}
        {paneFixture}
      />
    {/if}

    <StatusStrip
      connected={health.connected}
      socket={health.socket}
      programCount={programs.length}
      {build}
      {lastRead}
    />
  </div>
</div>

{#if cardProgram}
  {#key cardProgram.id}
    <ProgramCard
      program={cardProgram}
      run={running.find((r) => r.id === cardProgram.id)}
      inItsGui={!atHome && selected === cardProgram.id}
      tab={cardTabFixture ?? "overview"}
      onclose={() => (cardFor = null)}
      onopengui={pick}
      onchanged={() => void refresh()}
    />
  {/key}
{/if}

{#if noteOpen}
  {#key noteOpen.id}
    <NoteCard
      note={noteOpen}
      onclose={() => (noteFor = null)}
      onanswer={(reply, text, dismissed) =>
        answerNote(noteFor!, reply, text, dismissed)}
      onsource={(s) => (noteSrc = s)}
    />
  {/key}
{/if}

{#if settingsOpen}
  <Settings
    {mode}
    onclose={() => (settingsOpen = false)}
    onmode={(m) => (mode = m)}
    onthemechange={() => (themeGen += 1)}
  />
{/if}
