/* What the rail lists, and its unit is a GUI rather than a program.
 *
 * ⛔ BORIS, 2026-09-17 (section 11 requirement 16, which SUPERSEDES 12):
 * "Maybe the things that can be selected from the left are not only the
 * different programs but we can generalize it into different GUIs. So a GUI
 * can be a GUI of a program but it could also be a GUI of some internal `rig`
 * functionality like project management and things like that."
 *
 * ⛔ AND IT DISSOLVES THE PROMOTION PROBLEM RATHER THAN SOLVING IT. Section 5's
 * "PROMOTION IS DEAD" closed four doors against rig being a registered
 * program - no CapabilityMap entry, `meta` refuses "rig" as an invoke target,
 * `d.call` routes through `d.programs[program]`, and putting rig in the map
 * would place `rig.down` on the agent invoke surface. A GUI is not a program,
 * so an internal GUI in the rail asserts nothing about the registry and every
 * one of those closures stands. Nothing in this file registers anything.
 */

export type InternalGui = {
  id: string;
  /** What the rail's tooltip and the context bar call it. */
  title: string;
  /** One line, in the context bar, saying what the GUI is for. */
  note: string;
  /* ⛔ THE HUE, AND ONLY AN INTERNAL GUI MAY HAVE ONE (requirement 17).
   *
   * It is a member name from design/theme.js's own set, never a colour: the
   * shell resolves it to var(--h-<name>), so it moves with the theme and the
   * contrast gate already measures every member.
   *
   * WHY indigo AND NOT ONE OF THE OTHERS. The engine ships seven hues and five
   * carry a semantic role - rust is bad, amber is warn, sage is good, teal is
   * progress, steel is info. Only indigo and lilac carry none, so an identity
   * hue taken from either cannot be misread as a status. Lilac is left free
   * for the next internal GUI.
   */
  hue: string;
  /** A 16x16 path, drawn in the rail and nowhere else. */
  icon: string;
};

/* It once held PROJECT_CASE_GUI, the project and case GUI, wearing `indigo`. That
 * GUI left this window at plan/50 move 7: the planner is a program now, it
 * serves its own pane, and rig draws it through the pane tier like any other
 * program's. Requirement 16's mechanism stays because requirement 16 is his
 * and the next internal capability goes straight in here.
 *
 * ⛔ EACH ENTRY NEEDS ITS OWN BRANCH IN App.svelte. An entry here alone puts
 * a rail icon on screen that lands on the unserved pane.
 *
 * `indigo` and `lilac` are taken now; the other five carry a semantic role
 * and an identity hue must not be mistaken for a status.
 */
export const INTERNAL_GUIS: InternalGui[] = [
  /* plan/11, Boris 2026-12-03: "Lets have the default view of `rig` to show
   * my digest and not the dashboard - I can switch to the dashboard." First
   * in the rail because it is where the window opens. Indigo and lilac are
   * taken, so it wears steel, whose role is info: a digest is information,
   * and steel is marked identity-safe in design/theme.js. */
  {
    id: "digest",
    title: "My digest",
    note: "d2d's digest and my-space, rendered fresh each time it opens",
    hue: "steel",
    icon: "M2 1h12v14H2zM3.5 2.5v11h9v-11zM5 4.5h6V6H5zM5 7.5h6V9H5zM5 10.5h4V12H5z",
  },
  /* plan/55 requirement 28, Boris 2026-10-03: every capability of rig and of
   * each registered program, "kind of Swagger UI but for our needs". It is
   * rig's own surface, so it is an internal GUI and takes the free indigo.
   * App.svelte draws it in the branch the note above asks for. */
  {
    id: "capabilities",
    title: "Capabilities",
    note: "every command rig and its programs offer, in their own words, to try",
    hue: "indigo",
    icon: "M9.5 1 3 9h4.5L6.5 15 13 7H8.5z",
  },
  /* plan/55 requirement 29, decision 0266: rig's dated rules for programs
   * and agents, and which programs were built before which. It takes the
   * other free hue, lilac. */
  {
    id: "guidelines",
    title: "Guidelines",
    note: "what a program or an agent must be to work with rig, each rule dated",
    hue: "lilac",
    icon: "M1 3h4.5a2 2 0 0 1 2 2v9A1.5 1.5 0 0 0 6 12.5H1zM15 3h-4.5a2 2 0 0 0-2 2v9A1.5 1.5 0 0 1 10 12.5h5z",
  },
];

export function internalGui(id: string | null): InternalGui | null {
  if (!id) return null;
  return INTERNAL_GUIS.find((g) => g.id === id) ?? null;
}
