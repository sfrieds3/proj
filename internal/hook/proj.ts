// Written by `proj hook`. Edits are overwritten on the next run.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
	pi.on("before_agent_start", async (event, ctx) => {
		let text = "";
		try {
			const result = await pi.exec("proj", ["context", ctx.cwd, "--agent", "pi"], { timeout: 5000 });
			if (result.code === 0) text = result.stdout.trim();
		} catch {
			// No proj on PATH: add nothing.
		}
		if (!text) return;
		const options = event.systemPromptOptions;
		options.sections["proj_context"] = text;
		if (options.forceSystemPrompt !== undefined) {
			options.forceSystemPrompt += `\n\n<proj_context>\n${text}\n</proj_context>`;
		}
	});
}
