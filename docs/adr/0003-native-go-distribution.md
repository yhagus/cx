# Distribute a native Go executable

Use a single Go executable for both interactive commands and the optional quota watcher. Package the same Apple Silicon binary for curl and npm-compatible installs so that the watcher needs no JavaScript runtime. This keeps runtime dependencies small at the cost of a separate build for each supported architecture.
