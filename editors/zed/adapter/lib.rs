use zed_extension_api as zed;

struct Gobra;

impl zed::Extension for Gobra {
    fn new() -> Self {
        Self
    }

    fn language_server_command(
        &mut self,
        _id: &zed::LanguageServerId,
        worktree: &zed::Worktree,
    ) -> zed::Result<zed::Command> {
        let command = worktree.which("gobrapls").or_else(|| {
            // mage install uses this location even when Zed's PATH omits it.
            let (_, home) = worktree
                .shell_env()
                .into_iter()
                .find(|(key, value)| key == "HOME" && !value.is_empty())?;
            Some(format!("{home}/.local/bin/gobrapls"))
        });
        Ok(zed::Command {
            command: command.ok_or("Could not locate gobrapls in the worktree environment")?,
            args: Vec::new(),
            env: Vec::new(),
        })
    }
}

zed::register_extension!(Gobra);
