const EXACT_ROLES = new Map([
  ['agents.md', 'agent'],
  ['claude.md', 'agent'],
  ['gemini.md', 'agent'],
  ['codeowners', 'codeowners'],
]);

const DOCUMENT_ROLES = new Map([
  ['readme', 'readme'],
  ['license', 'license'],
  ['licence', 'license'],
  ['copying', 'license'],
  ['changelog', 'changelog'],
  ['contributing', 'contributing'],
  ['security', 'security'],
  ['code_of_conduct', 'code-of-conduct'],
]);

const DOCUMENT_EXTS = new Set(['md', 'mdx', 'rst', 'txt', 'adoc']);
const QUALIFIER = /^[a-z0-9]+(?:[-_][a-z0-9]+)*$/;

export function conventionalFileRole(name) {
  if (typeof name !== 'string' || !name) return null;
  const base = name.toLowerCase();
  if (EXACT_ROLES.has(base)) return EXACT_ROLES.get(base);
  if (DOCUMENT_ROLES.has(base)) return DOCUMENT_ROLES.get(base);

  const parts = base.split('.');
  if (parts.length < 2 || !DOCUMENT_EXTS.has(parts.at(-1))) return null;
  const role = DOCUMENT_ROLES.get(parts[0]);
  if (!role) return null;
  if (!parts.slice(1, -1).every((part) => QUALIFIER.test(part))) return null;
  return role;
}

export function conventionalFileBadge(name) {
  if (typeof name !== 'string') return null;
  switch (name.toLowerCase()) {
    case 'agents.md': return 'AI';
    case 'claude.md': return 'CL';
    case 'gemini.md': return 'GM';
    default: return null;
  }
}
