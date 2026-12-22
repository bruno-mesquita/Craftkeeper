// pumpkin.toml, the configuration file of Pumpkin: how to read and rewrite single values, and
// the main settings for the form. Keys are full dotted paths ("networking.java.motd"). Like
// internal/domain/toml.go, it knows what the game writes ("[table]" headers and one
// "key = value" per line) and refuses to change a value it cannot read.
import { PERMISSION_LEVELS, bool, choice, int, text } from './config-fields.js';

const SCALAR = /^("(?:[^"\\]|\\.)*"|'[^']*'|[^\s#"'[\]{}]+)(\s*(?:#.*)?)$/;

const ESCAPES = { b: '\b', t: '\t', n: '\n', f: '\f', r: '\r', e: '\x1b' };

function decode(v) {
  if (v[0] === "'") return v.slice(1, -1);
  if (v[0] !== '"') return v;
  return v.slice(1, -1).replace(/\\(u[0-9a-fA-F]{4}|U[0-9a-fA-F]{8}|.)/g, (_, c) =>
    c.length > 1 ? String.fromCodePoint(parseInt(c.slice(1), 16)) : (ESCAPES[c] ?? c));
}

const quoted = (v) => `"${v.replace(/[\\"]/g, '\\$&').replace(/[\x00-\x1f\x7f]/g, (c) =>
  `\\u${c.charCodeAt(0).toString(16).toUpperCase().padStart(4, '0')}`)}"`;

// path normalizes a dotted key or table name: no spaces around the dots, no quotes.
const path = (s) => s.split('.').map((p) => p.trim().replace(/^(["'])(.*)\1$/, '$2')).join('.');

const KEY = /^(\s*((?:[\w-]+|"[^"]*"|'[^']*')(?:\s*\.\s*(?:[\w-]+|"[^"]*"|'[^']*'))*)\s*=\s*)(.*?)(\r?)$/;

// depth counts the brackets a line opens minus those it closes, outside strings and comments.
function depth(line) {
  const bare = line.replace(/"(?:[^"\\]|\\.)*"|'[^']*'|#.*$/g, '');
  return bare.replace(/[^[{]/g, '').length - bare.replace(/[^\]}]/g, '').length;
}

// parse splits the file into lines, remembering the key each one sets and the table it is in.
function parse(content) {
  const values = new Map();
  let table = '';
  let quote = ''; // what ends the multi-line string being skipped
  let open = 0; // brackets still open in the multi-line array being skipped
  const lines = content === '' ? [] : content.split('\n').map((raw) => {
    const line = raw.trim();
    if (quote) {
      if (line.includes(quote)) quote = '';
      return { raw };
    }
    if (open > 0) {
      open += depth(line);
      return { raw };
    }
    if (line === '' || line[0] === '#') return { raw };
    if (line[0] === '[') {
      table = path(line.replace(/#.*$/, '').trim().replace(/^\[|\]$/g, ''));
      return { raw, header: table };
    }
    const m = KEY.exec(raw);
    if (!m) return { raw };
    const key = table ? `${table}.${path(m[2])}` : path(m[2]);
    const scalar = SCALAR.exec(m[3]);
    if (!scalar) {
      quote = ['"""', "'''"].find((q) => m[3].startsWith(q) && !m[3].slice(3).includes(q)) ?? '';
      if (/^[[{]/.test(m[3])) open = depth(m[3]);
      return { raw, key, table, unreadable: true };
    }
    values.set(key, decode(scalar[1]));
    return { raw, key, table, before: m[1], after: scalar[2] + m[4] };
  });
  return { lines, values };
}

// serialize rewrites the values of changed keys and adds the missing ones to their tables. It
// refuses what it cannot read, and to add a key whose table is written in another form (inline
// or with dotted keys): TOML forbids defining a table twice.
function serialize(lines, edits) {
  const out = lines.map((l) => ({ ...l }));
  if (out.length && out.at(-1).raw === '') out.pop(); // trailing newline
  for (const [key, v] of edits) {
    const value = LITERAL.has(key) ? v.trim() : quoted(v);
    const table = key.slice(0, Math.max(key.lastIndexOf('.'), 0));
    const line = out.find((l) => l.key === key);
    const blocked = !line && out.some((l) => l.key && (key.startsWith(`${l.key}.`)
      || (l.table.length < table.length && l.key.startsWith(`${table}.`))));
    if (line?.unreadable || blocked) throw new Error(`${key} is written in a way this form cannot edit; change it in the Files tab.`);
    if (line) {
      line.raw = `${line.before}${value}${line.after}`;
      continue;
    }
    const added = { raw: `${key.slice(key.lastIndexOf('.') + 1)} = ${value}`, key, table };
    const at = out.findIndex((l) => l.header === table);
    if (!table) out.unshift(added);
    else if (at >= 0) out.splice(at + 1, 0, added);
    else out.push(...(out.length ? [{ raw: '' }] : []), { raw: `[${table}]`, header: table }, added);
  }
  return `${out.map((l) => l.raw).join('\n')}\n`;
}

const GROUPS = [
  {
    title: 'Server list',
    hint: 'How the server appears in the multiplayer list.',
    fields: [
      { key: 'networking.java.motd', label: 'Message of the day', type: 'motd', default: 'A blazingly fast Pumpkin server!', description: 'Shown under the server name. Up to two lines; use the buttons to add colors and styles.' },
      int('networking.java.max_players', 'Max players', '1000', 0, 4294967295, 'How many players can be online at the same time. 0 means no limit.'),
    ],
  },
  {
    title: 'Gameplay',
    fields: [
      choice('default_gamemode', 'Game mode', 'Survival', [['Survival', 'Survival'], ['Creative', 'Creative'], ['Adventure', 'Adventure'], ['Spectator', 'Spectator']], 'Mode for new players.'),
      bool('force_gamemode', 'Force game mode', 'false', 'Put every player back in the game mode above whenever they join.'),
      choice('default_difficulty', 'Difficulty', 'Normal', [['Peaceful', 'Peaceful'], ['Easy', 'Easy'], ['Normal', 'Normal'], ['Hard', 'Hard']], 'Affects mob damage, hunger and more.'),
      bool('hardcore', 'Hardcore', 'false', 'Hard difficulty and players become spectators when they die.'),
      bool('pvp.enabled', 'Player vs. player', 'true', 'Players can damage each other.'),
      bool('allow_flight', 'Allow flight', 'false', 'Do not kick players who fly in survival.'),
      bool('allow_nether', 'Allow the Nether', 'true', 'Players can travel to the Nether.'),
      bool('allow_end', 'Allow the End', 'true', 'Players can travel to the End.'),
      int('spawn_protection', 'Spawn protection radius', '16', 0, 4294967295, 'Blocks around spawn that only operators can change. 0 turns it off.'),
    ],
  },
  {
    title: 'World',
    hint: 'The seed only affects a world that does not exist yet.',
    fields: [
      text('default_level_name', 'World folder', 'world', 'Folder of the world. Pointing to a new name creates a new world.'),
      text('seed', 'Seed', '', 'Leave empty for a random world. The game writes the seed it picked here.'),
    ],
  },
  {
    title: 'Players & security',
    fields: [
      bool('networking.java.online_mode', 'Verify accounts (online mode)', 'true', 'Only players with a real Minecraft account can join. Turning it off lets anyone use any name.', { warnWhen: 'false' }),
      bool('white_list', 'Whitelist', 'false', 'Only players on the whitelist can join (manage them in the Players tab).'),
      bool('enforce_whitelist', 'Enforce whitelist', 'false', 'Kick players who are not on the whitelist when it is reloaded.'),
      choice('op_permission_level', 'Operator level', '4', PERMISSION_LEVELS, 'What /op gives a player.'),
    ],
  },
  {
    title: 'Performance',
    fields: [
      int('networking.java.view_distance', 'View distance (chunks)', '16', 2, 64, 'How far players see. Lower uses less CPU and RAM.'),
      int('networking.java.simulation_distance', 'Simulation distance (chunks)', '16', 2, 64, 'How far from players the world keeps running (mobs, crops, redstone).'),
    ],
  },
];

// Settings written without quotes: numbers and booleans.
const LITERAL = new Set(['op_permission_level',
  ...GROUPS.flatMap((g) => g.fields).filter((f) => f.type === 'bool' || f.type === 'int').map((f) => f.key)]);

export const pumpkinConfig = {
  file: 'pumpkin.toml',
  parse,
  serialize,
  groups: GROUPS,
  showOther: false,
  worldKey: 'default_level_name',
  seedKey: 'seed',
  keepsSeed: true, // the game stores the random seed it picked: a new random world needs it empty
};
