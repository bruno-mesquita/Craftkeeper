// The configuration file of each software family.
import { propertiesConfig } from './config-properties.js';
import { pumpkinConfig } from './config-pumpkin.js';
import { SOFTWARE } from './server-actions.js';

const CONFIGS = { java: propertiesConfig, pumpkin: pumpkinConfig };

export const configFor = (loader) => CONFIGS[SOFTWARE[loader]?.family] ?? propertiesConfig;
