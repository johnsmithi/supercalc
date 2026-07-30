/**
 * Stand-in for `@/mocks/browser` in every build except mock mode.
 *
 * The dynamic import in main.tsx is already dead code in a production build, but
 * rolldown still emits the imported module as a standalone chunk — ~420 kB of
 * MSW that no browser ever fetches yet ships in the image. Aliasing the module
 * away at resolve time (see vite.config.ts) is what actually keeps it out.
 */
export const worker = {
  start: async (): Promise<void> => {},
};
