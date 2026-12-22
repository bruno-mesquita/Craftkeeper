// Field definitions of the settings form (properties-manager.js), shared by the configuration
// files it edits.

export const bool = (key, label, def, description, extra) => ({ key, label, type: 'bool', default: def, description, ...extra });
export const int = (key, label, def, min, max, description, extra) => ({ key, label, type: 'int', default: def, min, max, description, ...extra });
export const text = (key, label, def, description, extra) => ({ key, label, type: 'text', default: def, description, ...extra });
export const choice = (key, label, def, options, description) => ({ key, label, type: 'enum', default: def, options, description });

export const PERMISSION_LEVELS = [
  ['1', '1 · Bypass spawn protection'],
  ['2', '2 · Cheat commands and command blocks'],
  ['3', '3 · Multiplayer management (kick, ban, op)'],
  ['4', '4 · Everything, including /stop'],
];
