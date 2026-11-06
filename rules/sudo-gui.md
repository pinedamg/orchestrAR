---
name: sudo-gui-prompt
description: Always use sudo -A to prompt for password via GUI instead of hanging the terminal.
---
# Sudo GUI Prompt Rule

**Rule**: Whenever you (AGY) need to execute a command that requires root privileges using `sudo`, ALWAYS use the `-A` (askpass) flag.

If you are using `rtk`, the format should be `rtk proxy sudo -A <cmd>` or `rtk sudo -A <cmd>`.

**Why**: Running plain `sudo` in the agent's headless terminal will cause it to hang indefinitely waiting for standard input (stdin) that it cannot receive. Using `-A` ensures that if a password is required, the OS will display a graphical password dialog to the user.

**Important Note on `-n` vs `-A`**:
- `-n` (non-interactive) will simply fail immediately if a password is required.
- `-A` (askpass) will attempt to use the configured `SUDO_ASKPASS` program to prompt the user visually.

**Examples**:
```bash
# Correct
sudo -A apt-get update
rtk sudo -A systemctl restart docker

# Incorrect (Will hang the agent)
sudo apt-get update
rtk sudo systemctl restart docker
```
