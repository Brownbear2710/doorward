module.exports = {
  apps: [{
    name: 'doorward', script: './doorward.exe', cwd: __dirname,
    env: { PORT: 80 }, watch: false, autorestart: true, max_memory_restart: '64M', time: true
  }]
}
