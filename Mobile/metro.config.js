const path = require('node:path');
const {getDefaultConfig} = require('@react-native/metro-config');
const config = getDefaultConfig(__dirname);
config.watchFolders.push(path.resolve(__dirname, '../Shared'));
module.exports = config;
