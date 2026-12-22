// server.properties, the configuration file of the official server and the mod loaders: how to
// read and rewrite it, and the settings the form describes.
import { PERMISSION_LEVELS, bool, choice, int, text } from './config-fields.js';

// --- Java .properties format ---------------------------------------------------------

const ESCAPES = { t: '\t', n: '\n', r: '\r', f: '\f' };

function unescape(s) {
  return s.replace(/\\(u[0-9a-fA-F]{4}|.)/g, (_, c) =>
    c.length === 5 ? String.fromCharCode(parseInt(c.slice(1), 16)) : (ESCAPES[c] ?? c));
}

// escapeValue writes a value the way Java's Properties.store does: non-ASCII as \uXXXX,
// which every Minecraft version reads back correctly (e.g. § in the MOTD).
function escapeValue(v) {
  let out = '';
  for (let i = 0; i < v.length; i++) {
    const ch = v[i];
    const code = v.charCodeAt(i);
    if (ch === '\\') out += '\\\\';
    else if (ch === '\n') out += '\\n';
    else if (ch === '\r') out += '\\r';
    else if (ch === '\t') out += '\\t';
    else if (ch === ' ' && i === 0) out += '\\ ';
    else if ('=:#!'.includes(ch)) out += `\\${ch}`;
    else if (code < 0x20 || code > 0x7e) out += `\\u${code.toString(16).toUpperCase().padStart(4, '0')}`;
    else out += ch;
  }
  return out;
}

// parse splits the file into lines, remembering which key each line sets.
function parse(content) {
  const lines = content === '' ? [] : content.split('\n').map((raw) => {
    const bare = raw.endsWith('\r') ? raw.slice(0, -1) : raw;
    const text = bare.trimStart();
    if (text === '' || text[0] === '#' || text[0] === '!') return { raw };
    const m = /^((?:[^\\=:\s]|\\.)*)\s*[=:\s]?\s*(.*)$/.exec(text);
    return { raw, key: unescape(m[1]), value: unescape(m[2]), eol: raw.slice(bare.length) };
  });
  const values = new Map();
  for (const l of lines) if (l.key !== undefined) values.set(l.key, l.value);
  return { lines, values };
}

const escapeKey = (k) => k.replace(/[=:\s#!\\]/g, (c) => `\\${c}`);

// serialize rewrites the lines of changed keys and appends the keys the file lacked.
function serialize(lines, edits) {
  const pending = new Map(edits);
  const out = lines.map((l) => {
    if (l.key === undefined || !edits.has(l.key)) return l.raw;
    pending.delete(l.key);
    return `${escapeKey(l.key)}=${escapeValue(edits.get(l.key))}${l.eol}`;
  });
  if (out.length && out[out.length - 1] === '') out.pop(); // trailing newline
  for (const [k, v] of pending) out.push(`${escapeKey(k)}=${escapeValue(v)}`);
  return `${out.join('\n')}\n`;
}

const GROUPS = [
  {
    title: 'Server list',
    hint: 'How the server appears in the multiplayer list.',
    fields: [
      { key: 'motd', label: 'Message of the day', type: 'motd', default: 'A Minecraft Server', description: 'Shown under the server name. Up to two lines; use the buttons to add colors and styles.' },
      int('max-players', 'Max players', '20', 0, 2147483647, 'How many players can be online at the same time.'),
      bool('enable-status', 'Show in server list', 'true', 'When off, the server looks offline in the list but players can still join.'),
      bool('hide-online-players', 'Hide player names', 'false', 'Do not reveal who is online in the server list.'),
    ],
  },
  {
    title: 'Gameplay',
    fields: [
      choice('gamemode', 'Game mode', 'survival', [['survival', 'Survival'], ['creative', 'Creative'], ['adventure', 'Adventure'], ['spectator', 'Spectator']], 'Mode for new players.'),
      bool('force-gamemode', 'Force game mode', 'false', 'Put every player back in the game mode above whenever they join.'),
      choice('difficulty', 'Difficulty', 'easy', [['peaceful', 'Peaceful'], ['easy', 'Easy'], ['normal', 'Normal'], ['hard', 'Hard']], 'Affects mob damage, hunger and more.'),
      bool('hardcore', 'Hardcore', 'false', 'Hard difficulty and players become spectators when they die.'),
      bool('pvp', 'Player vs. player', 'true', 'Players can damage each other. Newer versions moved this to a game rule.'),
      bool('allow-flight', 'Allow flight', 'false', 'Do not kick players who fly in survival (needed by some mods).'),
      bool('allow-nether', 'Allow the Nether', 'true', 'Players can travel to the Nether.'),
      int('spawn-protection', 'Spawn protection radius', '16', 0, 2147483647, 'Blocks around spawn that only operators can change. 0 turns it off.'),
      bool('spawn-monsters', 'Spawn monsters', 'true', 'Hostile mobs can spawn.'),
      bool('spawn-animals', 'Spawn animals', 'true', 'Animals can spawn.'),
      bool('spawn-npcs', 'Spawn villagers', 'true', 'Villagers can spawn.'),
      bool('enable-command-block', 'Command blocks', 'false', 'Command blocks run their commands.'),
      int('player-idle-timeout', 'Idle kick (minutes)', '0', 0, 2147483647, 'Kick players idle for this long. 0 never kicks.'),
    ],
  },
  {
    title: 'World',
    hint: 'Generation settings only affect a world that does not exist yet.',
    fields: [
      text('level-name', 'World folder', 'world', 'Folder of the world. Pointing to a new name creates a new world.'),
      text('level-seed', 'Seed', '', 'Leave empty for a random world.'),
      choice('level-type', 'World type', 'minecraft:normal', [
        ['minecraft:normal', 'Normal'], ['minecraft:flat', 'Superflat'], ['minecraft:large_biomes', 'Large biomes'],
        ['minecraft:amplified', 'Amplified'], ['minecraft:single_biome_surface', 'Single biome'],
      ], 'Terrain generator for a new world.'),
      bool('generate-structures', 'Generate structures', 'true', 'Villages, temples, strongholds and so on.'),
      text('generator-settings', 'Generator settings', '{}', 'JSON options for Superflat and Single biome worlds.', { mono: true }),
      int('max-world-size', 'World border radius', '29999984', 1, 29999984, 'Largest possible world border, in blocks.'),
      text('initial-enabled-packs', 'Enabled data packs', 'vanilla', 'Comma-separated data packs turned on when the world is created.', { mono: true }),
      text('initial-disabled-packs', 'Disabled data packs', '', 'Comma-separated data packs left off when the world is created.', { mono: true }),
    ],
  },
  {
    title: 'Players & security',
    fields: [
      bool('online-mode', 'Verify accounts (online mode)', 'true', 'Only players with a real Minecraft account can join. Turning it off lets anyone use any name.', { warnWhen: 'false' }),
      bool('white-list', 'Whitelist', 'false', 'Only players on the whitelist can join (manage them in the Players tab).'),
      bool('enforce-whitelist', 'Enforce whitelist', 'false', 'Kick players who are not on the whitelist when it is reloaded.'),
      bool('enforce-secure-profile', 'Require signed chat', 'true', 'Players must have a Mojang-signed key to join.'),
      bool('prevent-proxy-connections', 'Block proxies', 'false', 'Kick players whose IP does not match the one Mojang saw.'),
      choice('op-permission-level', 'Operator level', '4', PERMISSION_LEVELS, 'What /op gives a player.'),
      choice('function-permission-level', 'Function level', '2', PERMISSION_LEVELS, 'Permission of commands run by functions.'),
      bool('accepts-transfers', 'Accept transfers', 'false', 'Accept players sent here by another server with /transfer.'),
    ],
  },
  {
    title: 'Performance',
    fields: [
      int('view-distance', 'View distance (chunks)', '10', 3, 32, 'How far players see. Lower uses less CPU and RAM.'),
      int('simulation-distance', 'Simulation distance (chunks)', '10', 3, 32, 'How far from players the world keeps running (mobs, crops, redstone).'),
      int('max-tick-time', 'Watchdog (ms)', '60000', -1, 9223372036854775807, 'Stop the server if one tick takes longer than this. -1 turns it off.'),
      int('network-compression-threshold', 'Compression threshold (bytes)', '256', -1, 2147483647, 'Compress packets larger than this. -1 turns compression off.'),
      int('entity-broadcast-range-percentage', 'Entity view range (%)', '100', 10, 1000, 'How far away entities are sent to players.'),
      bool('sync-chunk-writes', 'Synchronous chunk writes', 'true', 'Safer against data loss, slower to save.'),
      int('rate-limit', 'Packet rate limit', '0', 0, 2147483647, 'Kick players sending more packets per second. 0 turns it off.'),
      int('max-chained-neighbor-updates', 'Chained block updates', '1000000', -1, 2147483647, 'Limit of consecutive block updates. Negative means no limit.'),
      choice('region-file-compression', 'Region compression', 'deflate', [['deflate', 'Deflate (default)'], ['lz4', 'LZ4 (faster, larger)'], ['none', 'None']], 'How world chunks are compressed on disk.'),
      int('pause-when-empty-seconds', 'Pause when empty (seconds)', '60', 0, 2147483647, 'Pause the world after it has been empty this long. 0 never pauses.'),
      bool('use-native-transport', 'Native networking', 'true', 'Use Linux epoll for networking.'),
    ],
  },
  {
    title: 'Resource pack',
    fields: [
      text('resource-pack', 'Resource pack URL', '', 'Direct download link offered to players when they join.', { mono: true }),
      text('resource-pack-sha1', 'SHA-1', '', 'Checksum of the pack, so players re-download it only when it changes.', { mono: true }),
      text('resource-pack-id', 'Pack ID', '', 'UUID of the pack.', { mono: true }),
      bool('require-resource-pack', 'Require the pack', 'false', 'Players who decline the pack are disconnected.'),
      text('resource-pack-prompt', 'Prompt', '', 'Message shown when the pack is offered (JSON text).'),
    ],
  },
  {
    title: 'Advanced',
    fields: [
      text('server-ip', 'Bind address', '', 'Leave empty: inside the container the server must listen on every address.', { warnWhenNot: '' }),
      bool('log-ips', 'Log IP addresses', 'true', 'Write player IPs to the log when they join.'),
      bool('broadcast-console-to-ops', 'Show console commands to ops', 'true', 'Operators see the output of commands run from the console.'),
      bool('broadcast-rcon-to-ops', 'Show RCON commands to ops', 'true', 'Operators see the output of commands run over RCON.'),
      bool('enable-query', 'GameSpy query', 'false', 'The query port is not published by the container, so this has no effect outside it.'),
      int('query.port', 'Query port', '25565', 1, 65535, 'Port of the query protocol (not published).'),
      bool('enable-jmx-monitoring', 'JMX monitoring', 'false', 'Expose tick time beans over JMX.'),
      bool('enable-code-of-conduct', 'Code of conduct', 'false', 'Show the files in codeofconduct/ to players when they join.'),
      text('text-filtering-config', 'Text filtering config', '', 'Chat filter service configuration.', { mono: true }),
      int('text-filtering-version', 'Text filtering version', '0', 0, 1, 'Format of the text filtering config.'),
      text('bug-report-link', 'Bug report link', '', 'Link shown to players in the pause menu.', { mono: true }),
      text('management-server-host', 'Management API host', 'localhost', 'Host of the server management API.', { mono: true }),
      int('management-server-port', 'Management API port', '0', 0, 65535, 'Port of the server management API (not published). 0 picks one.'),
      bool('management-server-enabled', 'Management API', 'false', 'Turn on the server management API (not published by the container).'),
      bool('management-server-tls-enabled', 'Management API TLS', 'true', 'Serve the management API over TLS.'),
      text('management-server-secret', 'Management API secret', '', 'Secret clients must send to the management API.', { secret: true }),
      text('status-heartbeat-interval', 'Status heartbeat (seconds)', '0', 'Interval of management API status heartbeats. 0 turns them off.', { mono: true }),
    ],
  },
  {
    title: 'Managed by the panel',
    hint: 'The container depends on these values, so they are read-only here.',
    fields: [
      text('server-port', 'Server port', '25565', 'The game always listens on 25565 inside the container; players connect to the panel port shown in the header.', { readonly: true }),
      bool('enable-rcon', 'RCON', 'false', 'The panel sends commands through the console, so RCON is always off.', { readonly: true }),
      text('rcon.port', 'RCON port', '25575', 'Unused while RCON is off.', { readonly: true }),
      text('rcon.password', 'RCON password', '', 'Unused while RCON is off.', { readonly: true, secret: true }),
    ],
  },
];

export const propertiesConfig = {
  file: 'server.properties',
  parse,
  serialize,
  groups: GROUPS,
  showOther: true, // settings the form does not describe are listed too
  worldKey: 'level-name',
  seedKey: 'level-seed',
};
