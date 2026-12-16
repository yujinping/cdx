import { diffGitArtifacts } from './artifacts.js';

export function createArtifactTracker() {
  let sequence = 0;
  let active = null;

  const isCurrent = (token) => Boolean(active && !active.finalized && active.token === token);

  return {
    start({ threadId, turnId, cwd, baseline }) {
      sequence += 1;
      active = {
        token: sequence,
        threadId: threadId || '',
        turnId: turnId || '',
        cwd: cwd || '',
        baseline: baseline instanceof Map ? baseline : null,
        items: [],
        finalized: false,
      };
      return sequence;
    },

    apply(token, snapshot) {
      if (!isCurrent(token) || !active.baseline || !(snapshot instanceof Map)) return false;
      active.items = diffGitArtifacts(active.baseline, snapshot, active.cwd);
      return true;
    },

    finish(token, snapshot) {
      if (!isCurrent(token) || !active.baseline || !(snapshot instanceof Map)) return false;
      active.items = diffGitArtifacts(active.baseline, snapshot, active.cwd);
      active.finalized = true;
      return true;
    },

    list(turnId) {
      if (!active || active.turnId !== turnId) return [];
      return active.items.slice();
    },

    current() {
      if (!active) return null;
      return {
        token: active.token, threadId: active.threadId, turnId: active.turnId,
        cwd: active.cwd, finalized: active.finalized, hasBaseline: Boolean(active.baseline),
      };
    },
  };
}
