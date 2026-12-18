import type { AppBindings } from "./bridge";
import type {
  CapabilityDiagnosticsReport,
  CredentialDiagnosticReport,
  CommandInfo,
  MCPServerInput,
  MCPMarketplaceView,
  PluginInstallOptions,
  PluginView,
  ServerView,
  SkillRootView,
  SkillView,
  SubagentProfileInput,
} from "./types";

export function makeMockCapabilities() {
  const credentialDiagnostics = (actions: string[] = []): CredentialDiagnosticReport => ({
    home: "/mock/.deepzora",
    credentialPath: "/mock/.deepzora/.env",
    pendingTransactions: 0,
    checks: [],
    actions,
  });
  // Browser fixtures must publish the same current state contract as the host.
  function mockMCPServerView(server: ServerView): ServerView {
    let availability = "available_on_demand";
    if (!server.enabled) availability = "disabled";
    else if (server.runtimeState === "ready") availability = "connected";
    else if (server.runtimeState === "connecting") availability = "starting";
    else if (server.runtimeState === "issue") {
      availability = server.requiresLaunchApproval ? "project_auth_changed"
        : server.authStatus === "required" || server.authStatus === "possible" ? "auth_required" : "start_failed";
    }
    return { ...server, availability };
  }
  let capServers: ServerView[] = [
    {
      name: "project-knowledge",
      transport: "http",
      status: "connected",
      enabled: true,
      runtimeState: "ready",
      availability: "connected",
      configured: true,
      source: "project",
      configSource: "deepzora.toml",
      url: "https://mcp.example.test/project",
      tools: 3,
      prompts: 0,
      resources: 1,
      toolList: [
        { name: "search_knowledge", description: "Search the project knowledge base.", readOnlyHint: true },
        { name: "get_document", description: "Read a knowledge-base document.", readOnlyHint: true },
        { name: "list_topics", description: "List available knowledge topics.", readOnlyHint: true },
      ],
    },
    {
      name: "github",
      transport: "stdio",
      status: "connected",
      enabled: true,
      runtimeState: "ready",
      availability: "connected",
      configured: true,
      command: "npx",
      args: ["-y", "@modelcontextprotocol/server-github"],
      tools: 4,
      prompts: 2,
      resources: 0,
      toolList: [
        { name: "issue_read", description: "Read GitHub issue details and comments.", readOnlyHint: true },
        { name: "pull_request_read", description: "Read pull request metadata, files, and review threads.", readOnlyHint: true },
        { name: "search_issues", description: "Search issues and pull requests.", readOnlyHint: true },
        { name: "issue_write", description: "Create or update GitHub issues." },
      ],
    },
    {
      name: "linear",
      transport: "http",
      status: "initializing",
      enabled: true,
      runtimeState: "connecting",
      availability: "starting",
      configured: true,
      url: "https://mcp.linear.app/mcp",
      authStatus: "possible",
      authUrl: "https://mcp.linear.app/mcp",
      tools: 8,
      prompts: 0,
      resources: 0,
      toolList: [
        { name: "list_issues", description: "List and filter Linear issues." },
        { name: "get_issue", description: "Fetch a Linear issue by id or key." },
        { name: "create_issue", description: "Create a Linear issue." },
        { name: "update_issue", description: "Update status, assignee, priority, or labels." },
        { name: "list_projects", description: "List Linear projects." },
        { name: "get_project", description: "Fetch project details." },
        { name: "list_teams", description: "List Linear teams." },
        { name: "search", description: "Search Linear workspace objects." },
      ],
    },
    { name: "figma", transport: "http", status: "failed", enabled: true, runtimeState: "issue", availability: "auth_required", configured: true, url: "https://mcp.figma.com/mcp", authStatus: "required", authUrl: "https://mcp.figma.com/mcp", tools: 0, prompts: 0, resources: 0, error: "connect: 401 unauthorized" },
  ];
  const capSkills: SkillView[] = [
    {
      name: "explore", description: "Investigate the codebase in an isolated subagent", scope: "builtin", runAs: "subagent", enabled: true,
      allowedTools: ["read_file", "ls", "glob", "grep", "code_index"], invocation: "/explore", invocationMode: "auto",
      configuredModel: "deepseek/deepseek-v4-pro", configuredEffort: "high",
    },
    { name: "research", description: "Combine web_fetch + code reading in an isolated subagent", scope: "builtin", runAs: "subagent", enabled: true, allowedTools: ["read_file", "ls", "glob", "grep", "code_index", "web_fetch"], invocation: "/research", invocationMode: "auto" },
    { name: "review", description: "Review the staged diff", scope: "project", sourceDir: "~/projects/deepzora/.deepzora/skills", runAs: "inline", enabled: false, invocation: "/review" },
    { name: "init", description: "Scaffold a DEEPZORA.md for this repo", scope: "builtin", runAs: "inline", enabled: true, invocation: "/init" },
    {
      name: "my-formatter", description: "Formats code the way I like it", scope: "global", sourceDir: "~/.deepzora/skills", runAs: "subagent", enabled: true,
      model: "deepseek-pro", effort: "high", allowedTools: ["read_file", "edit_file"], color: "amber", invocation: "/my-formatter", invocationMode: "manual",
      body: "You are a code formatting assistant. Reformat the given file to match project style without changing behavior.",
    },
  ];
  let capSkillRoots: SkillRootView[] = [
    { dir: "~/projects/deepzora/.deepzora/skills", scope: "project", priority: 1, status: "missing", enabled: true, configured: false, removable: true, skills: 0 },
    {
      dir: "~/my-skills",
      scope: "custom",
      priority: 5,
      status: "ok",
      enabled: true,
      configured: true,
      removable: true,
      skills: 1,
      skillItems: [{ name: "review", description: "Review the staged diff", scope: "custom", runAs: "inline" }],
    },
    {
      dir: "~/.deepzora/skills",
      scope: "global",
      priority: 6,
      status: "ok",
      enabled: true,
      configured: false,
      removable: true,
      skills: 2,
      skillItems: [
        { name: "explore", description: "Investigate the codebase in an isolated subagent", scope: "global", runAs: "subagent" },
        { name: "init", description: "Scaffold a DEEPZORA.md for this repo", scope: "global", runAs: "inline" },
      ],
    },
  ];
  let capPlugins: PluginView[] = [];
  return {
    async Commands() {
      const commands: CommandInfo[] = [
        { name: "new", description: "start new session; save transcript", kind: "builtin" as const, group: "actions" },
        { name: "clear", description: "discard current context", kind: "builtin" as const, group: "actions" },
        { name: "compact", description: "Summarize older history to free up context", kind: "builtin" as const, group: "actions" },
        { name: "model", description: "Switch model", kind: "builtin" as const, group: "actions" },
        { name: "effort", description: "Set reasoning effort", kind: "builtin" as const, group: "actions" },
        { name: "skill", description: "List skills", kind: "builtin" as const, group: "skills" },
        { name: "mcp", description: "Manage MCP servers", kind: "builtin" as const, group: "integrations" },
        { name: "plugins", description: "Manage plugin packages", kind: "builtin" as const, group: "integrations" },
        { name: "review", description: "Review the staged diff", hint: "[focus]", kind: "custom" as const, group: "skills" },
      ];
      const seen = new Set(commands.map((command) => command.name));
      for (const skill of capSkills) {
        if (skill.enabled === false) continue;
        const name = (skill.invocation || `/${skill.name}`).replace(/^\/+/, "");
        if (!name || seen.has(name)) continue;
        seen.add(name);
        commands.push({
          name,
          description: skill.description,
          kind: skill.runAs === "subagent" ? "subagent" : "skill",
          group: skill.runAs === "subagent" ? "subagents" : "skills",
          color: skill.color,
        });
      }
      return commands;
    },
    async Capabilities() {
      return {
        servers: capServers.map(mockMCPServerView),
        skills: capSkills.map((s) => ({ ...s })),
        skillRoots: capSkillRoots.map((s) => ({ ...s })),
        plugins: capPlugins.map((p) => ({ ...p })),
      };
    },
    async MCPServers() {
      return capServers.map(mockMCPServerView);
    },
    async MCPCapabilityMatrix() {
      return { views: [], hostProfile: "desktop-apps-2026-01-26-v1" };
    },
    async MCPMarketplace(query: string) {
      const servers = [
        {
          name: "io.modelcontextprotocol/server-filesystem",
          suggestedName: "server-filesystem",
          title: "Filesystem",
          description: "Secure file operations through MCP.",
          version: "1.0.0",
          installable: true,
          transport: "stdio",
          command: "npx",
          args: ["-y", "@modelcontextprotocol/server-filesystem@1.0.0"],
        },
        {
          name: "io.example/manual",
          suggestedName: "manual",
          title: "Manual setup example",
          description: "Requires an API key before installation.",
          version: "1.0.0",
          installable: false,
          unavailableReason: "package requires environment variables or arguments",
          args: [],
        },
      ];
      const normalized = query.trim().toLowerCase();
      return {
        servers: normalized ? servers.filter((entry) => [entry.name, entry.title, entry.description].join(" ").toLowerCase().includes(normalized)) : servers,
        cached: false,
      } as MCPMarketplaceView;
    },
    async MCPMarketplaceResolve(registryName: string) {
      const result = await this.MCPMarketplace(registryName);
      const entry = result.servers.find((candidate) => candidate.name.toLowerCase() === registryName.trim().toLowerCase());
      if (!entry) throw new Error(`MCP Registry has no server named ${JSON.stringify(registryName)}`);
      return entry;
    },
    async SkillsSettings() {
      return {
        skills: capSkills.map((s) => ({ ...s })),
        skillRoots: capSkillRoots.map((s) => ({ ...s })),
        allowImplicitInvocation: true,
      };
    },
    async RuntimeDoctor() {
      return {
        text: "runtime status: mock\nrecoverability: clean=true irreversible=false\nresume: allow=true cleanRollback=true\n",
        publishedGeneration: 0,
        allowResume: true,
        cleanRollback: true,
        hasIrreversible: false,
        noOpRebuilds: 0,
        fullRebuilds: 0,
        subgraphRebuilds: 0,
        staleDrops: 0,
        admissionRejected: 0,
      };
    },
    async CapabilityDiagnostics(includeSessionRuntime: boolean) {
      const report: CapabilityDiagnosticsReport = {
        schema_version: 1,
        root: "<workspace>",
        live: false,
        summary: {
          errors: 0,
          warnings: 1,
          infos: includeSessionRuntime ? 1 : 0,
          instructions: 1,
          skills: capSkills.length,
          commands: 0,
          hooks: 0,
          plugins: capPlugins.length,
          mcp_servers: capServers.length,
        },
        instructions: { docs: [{ path: "<workspace>/AGENTS.md", scope: "project", directory: "<workspace>", depth: 0, order: 1 }] },
        skills: {
          roots: [{ path: "<workspace>/.deepzora/skills", scope: "project", status: "ok" }],
          entries: capSkills.map((s) => ({
            name: s.name,
            description: s.description,
            scope: s.scope,
            path: "(mock)",
            status: "winner",
            run_as: s.runAs,
          })),
          winners: capSkills.length,
          shadowed: 0,
        },
        commands: { roots: [], entries: [], winners: 0, shadowed: 0 },
        hooks: { trusted_project: true, project_defines_hooks: false, sources: [], entries: [] },
        plugins: {
          packages: capPlugins.map((p) => ({
            name: p.name,
            enabled: p.enabled,
            root: p.root || "<external>/plugin",
            skills: p.skills ?? 0,
            commands: 0,
            hooks: p.hooks ?? 0,
            mcp_servers: p.mcpServers ?? 0,
            status: p.enabled ? "ok" : "disabled",
          })),
        },
        mcp: {
          servers: capServers.map((s) => ({
            name: s.name,
            transport: s.transport || "stdio",
            start_intent: !s.enabled ? "off" : "automatic",
            source: "toml",
            runtime_status: includeSessionRuntime ? s.status || "connected" : undefined,
            tool_count: s.tools,
            env_keys: s.envKeys ?? [],
            header_keys: s.headerKeys ?? [],
          })),
        },
        issues: [
          {
            severity: "warning",
            code: "skill.missing_description",
            subsystem: "skills",
            name: "example",
            message: "mock warning for browser harness",
            remediation: "Add a description frontmatter field",
            settings_tab: "skills",
          },
          ...(includeSessionRuntime
            ? [{
              severity: "info" as const,
              code: "mcp.runtime_unavailable",
              subsystem: "mcp",
              message: "browser mock has no live Host; runtime fields are synthetic",
              settings_tab: "mcp",
            }]
            : []),
        ],
      };
      return JSON.parse(JSON.stringify(report)) as CapabilityDiagnosticsReport;
    },
    async CredentialDiagnostics(_probe: boolean) {
      return credentialDiagnostics();
    },
    async RepairCredentials(dryRun: boolean) {
      return credentialDiagnostics([dryRun ? "would repair credential access" : "repaired credential access"]);
    },
    async RetryAuthenticationForTab(_tabId: string) {
      return { status: "ready" };
    },
    async Plugins() {
      return capPlugins.map((p) => ({ ...p }));
    },
    async SearchPluginCatalog() {
      return JSON.stringify({ entries: [{ id: "community/review-checklist", spec: "catalog:community/review-checklist@1.0.0", name: "Review Checklist", repo: "SivanCola/deepzora-plugins", path: "packages/review-checklist", commit: "762d58f80167bdc0059eacb230afb88c32e42df3", version: "1.0.0", channel: "community", summary: { en: "Review changes and test coverage.", zh: "审阅改动与测试覆盖。" }, capabilities: ["Skills"] }] });
    },
    async DiscoverOfficialPlugins() {
      return JSON.stringify([{
        schemaVersion: 1, id: "official/browser", name: "Browser", version: "0.1.0", description: "Built-in browser control module.",
        platform: "darwin", arch: "arm64", hostProtocol: "deepzora.host/v1", digest: "sha256:" + "0".repeat(64), signature: "mock",
        dependencies: [{ id: "official/team", version: "^0.1.0" }],
      }]);
    },
    async PlanOfficialPlugin(source: string, id: string) {
      const descriptor = { schemaVersion: 1, id, name: id.split("/").pop() || id, version: "0.1.0", platform: "darwin", arch: "arm64", hostProtocol: "deepzora.host/v1", digest: "sha256:" + "0".repeat(64), signature: "mock" };
      return JSON.stringify({ planId: "mock-official-plan", rootId: id, source, actions: [{ id, name: descriptor.name, version: "0.1.0", operation: "install", enabled: true, manifestKind: "official", descriptor }], locks: [], warnings: [] });
    },
    async InstallOfficialPlugin(_source: string, id: string, planId: string) {
      return JSON.stringify({ planId, actions: [{ id, name: id.split("/").pop() || id, version: "0.1.0", operation: "install", enabled: true }], installed: [] });
    },
    async PlanPluginInstall(source: string, options: PluginInstallOptions) {
      const name = options.name || source.split("/").filter(Boolean).pop()?.replace(/\.git$/, "") || "plugin";
      return JSON.stringify({
        ok: true,
        status: "planned",
        kind: "plugin",
        planId: "mock-market-plan",
        actions: [{ kind: "plugin", action: "install_plugin_package", name, source, status: "planned" }],
      });
    },
    async InstallPlugin(source: string, options: PluginInstallOptions) {
      if (/^(catalog|topic):/.test(source) && options.planId !== "mock-market-plan") throw new Error("Missing catalog approval");
      const name = options.name || source.split("/").filter(Boolean).pop()?.replace(/\.git$/, "") || "plugin";
      const existing = capPlugins.findIndex((p) => p.name === name);
      const view: PluginView = {
        name,
        version: "dev",
        description: "Mock plugin",
        source,
        root: `~/.deepzora/plugins/${name}`,
        manifestKind: "deepzora",
        enabled: true,
        skills: 1,
        hooks: 0,
        mcpServers: 0,
        skillDetails: [{ name: "plan", description: "Plan work before implementation", invocation: "/plan", runAs: "inline" }],
      };
      if (existing >= 0) capPlugins[existing] = view;
      else capPlugins.push(view);
      return JSON.stringify({ ok: true, status: "done", kind: "plugin", actions: [{ kind: "plugin", name }] });
    },
    async RemovePlugin(name: string) {
      capPlugins = capPlugins.filter((p) => p.name !== name);
    },
    async SetPluginEnabled(name: string, enabled: boolean) {
      capPlugins = capPlugins.map((p) => p.name === name ? { ...p, enabled } : p);
    },
    async UpdatePlugin(name: string) {
      capPlugins = capPlugins.map((p) => p.name === name ? { ...p, version: p.version || "dev" } : p);
      return JSON.stringify({ ok: true, status: "done", kind: "plugin", name });
    },
    async PluginDoctor(name: string) {
      return capPlugins.find((p) => p.name === name) || {
        name,
        root: "",
        enabled: false,
        skills: 0,
        hooks: 0,
        mcpServers: 0,
        error: "plugin is not installed",
      };
    },
    async InstallMCPServer(input: MCPServerInput) {
      const tools = input.transport === "stdio" ? 3 : 5;
      capServers.push({
        name: input.name,
        transport: input.transport,
        status: input.autoStart === false ? "disabled" : "connected",
        enabled: input.autoStart !== false,
        runtimeState: input.autoStart === false ? "idle" : "ready",
        availability: input.autoStart === false ? "disabled" : "connected",
        configured: true,
        command: input.command,
        args: input.args,
        url: input.url,
        envKeys: input.env ? Object.keys(input.env).sort() : undefined,
        headerKeys: input.headers ? Object.keys(input.headers).sort() : undefined,
        tools,
        prompts: 0,
        resources: 0,
        toolList: Array.from({ length: tools }, (_, i) => ({
          name: `${input.name}_tool_${i + 1}`,
          description: `Mock tool ${i + 1} exposed by ${input.name}.`,
        })),
      });
      return { name: input.name, state: "ready" as const, toolCount: tools, action: "none" as const, message: `${input.name} is ready` };
    },
    async UpdateMCPServer(name: string, input: MCPServerInput) {
      capServers = capServers.map((s) => {
        if (s.name !== name) return s;
        const connected = s.status === "connected" || s.status === "failed" || s.enabled;
        const enabled = input.autoStart ?? s.enabled;
        const nextStatus = !enabled ? "disabled" : connected ? "connected" : "deferred";
        const nextTools = nextStatus === "connected" ? s.tools || (input.transport === "stdio" ? 3 : 5) : 0;
        return {
          ...s,
          transport: input.transport,
          status: nextStatus,
          enabled,
          runtimeState: nextStatus === "connected" ? "ready" : "idle",
          command: input.transport === "stdio" ? input.command : "",
          args: input.transport === "stdio" ? input.args : [],
          url: input.transport === "stdio" ? "" : input.url,
          envKeys: input.env ? Object.keys(input.env).sort() : s.envKeys,
          headerKeys: input.headers ? Object.keys(input.headers).sort() : s.headerKeys,
          tools: nextTools,
          error: undefined,
          authStatus: nextStatus !== "connected" && input.transport !== "stdio" ? "possible" : undefined,
          authUrl: nextStatus !== "connected" && input.transport !== "stdio" ? input.url : undefined,
        };
      });
    },
    async RemoveMCPServer(name: string) {
      capServers = capServers.filter((s) => s.name !== name);
    },
    async AuthenticateMCPServer(name: string) {
      capServers = capServers.map((s) => s.name === name
        ? { ...s, status: "connected", runtimeState: "ready", enabled: true, tools: s.tools || 4, error: undefined, authStatus: "none", authUrl: undefined }
        : s);
    },
    async ReconnectMCPServer(name: string) {
      capServers = capServers.map((s) =>
        s.name === name
          ? { ...s, status: "initializing", runtimeState: "connecting", error: undefined, authStatus: undefined, authUrl: undefined }
          : s,
      );
      await new Promise((r) => setTimeout(r, 400));
      capServers = capServers.map((s) =>
        s.name === name ? { ...s, status: "connected", runtimeState: "ready", tools: s.tools || 4 } : s,
      );
    },
    async ClearMCPServerAuthentication(name: string) {
      capServers = capServers.map((s) =>
        s.name === name
          ? {
            ...s,
            status: s.enabled ? "initializing" : "disabled",
            runtimeState: s.enabled ? "connecting" : "idle",
            tools: 0,
            error: undefined,
            authStatus: s.transport !== "stdio" ? "possible" : undefined,
            authUrl: s.transport !== "stdio" ? s.url : undefined,
            authConfigured: undefined,
          }
          : s,
      );
    },
    async PickSkillFolder() {
      return "~/my-skills";
    },
    async PickPluginFolder() {
      return "~/plugins/superpowers";
    },
    async AddSkillPath(path: string) {
      const dir = path.trim() || "~/my-skills";
      if (!capSkillRoots.some((r) => r.scope === "custom" && r.dir === dir)) {
        capSkillRoots.push({
          dir,
          scope: "custom",
          priority: capSkillRoots.length + 1,
          status: "ok",
          enabled: true,
          configured: true,
          removable: true,
          skills: 1,
          skillItems: [{ name: "local-dev", description: "Local custom development workflow", scope: "custom", runAs: "inline" }],
        });
      }
      if (!capSkills.some((s) => s.name === "local-dev")) {
        capSkills.push({ name: "local-dev", description: "Local custom development workflow", scope: "custom", runAs: "inline", enabled: true });
      }
    },
    async RemoveSkillPath(path: string) {
      capSkillRoots = capSkillRoots.filter((r) => r.dir !== path);
      if (!capSkillRoots.some((r) => r.scope === "custom")) {
        const idx = capSkills.findIndex((s) => s.name === "local-dev");
        if (idx >= 0) capSkills.splice(idx, 1);
      }
    },
    async SetSkillPathEnabled(path: string, enabled: boolean) {
      const root = capSkillRoots.find((r) => r.dir === path);
      if (root) {
        root.enabled = enabled;
        root.status = enabled ? "ok" : "disabled";
        root.skills = enabled ? (root.skillItems?.length ?? 0) : 0;
      }
    },
    async RefreshSkills() { },
    async ReloadCommands() { },
    async SetSkillEnabled(name: string, enabled: boolean) {
      const skill = capSkills.find((s) => s.name === name);
      if (skill) skill.enabled = enabled;
    },
    async SetSkillImplicitInvocation(_enabled: boolean) { },
    async AvailableSubagentTools() {
      return [
        { name: "read_file", description: "Read a file's contents", readOnlyHint: true },
        { name: "ls", description: "List a directory", readOnlyHint: true },
        { name: "glob", description: "Find files by name pattern", readOnlyHint: true },
        { name: "grep", description: "Search file contents", readOnlyHint: true },
        { name: "code_index", description: "Look up symbol definitions and file outlines", readOnlyHint: true },
        { name: "edit_file", description: "Edit an existing file" },
        { name: "write_file", description: "Write a new file" },
        { name: "bash", description: "Run a shell command" },
        { name: "web_fetch", description: "Fetch a URL" },
      ];
    },
    async CreateSubagentProfile(input: SubagentProfileInput) {
      const name = input.name.trim();
      const builtinNames = ["init", "explore", "research", "install-capability", "review", "security-review", "test"];
      if (builtinNames.includes(name)) throw new Error(`"${name}" is a built-in subagent name and cannot be reused`);
      if (capSkills.some((s) => s.name === name)) throw new Error(`"${name}" already exists`);
      capSkills.push({
        name, description: input.description, scope: input.scope === "project" ? "project" : "global",
        runAs: "subagent", enabled: true, model: input.model, effort: input.effort,
        allowedTools: input.allowedTools, color: input.color, invocation: `/${name}`, invocationMode: "manual",
      });
      return `~/.deepzora/skills/${name}/SKILL.md`;
    },
    async UpdateSubagentProfile(name: string, scope: string, input: SubagentProfileInput) {
      const skill = capSkills.find((s) => s.name === name && s.scope === scope);
      if (!skill) throw new Error(`"${name}" resolves at a different scope — refusing to update`);
      skill.description = input.description;
      skill.color = input.color;
      skill.model = input.model;
      skill.effort = input.effort;
      skill.allowedTools = input.allowedTools;
    },
    async DeleteSubagentProfile(name: string, scope: string) {
      const idx = capSkills.findIndex((s) => s.name === name && s.scope === scope);
      if (idx < 0) throw new Error(`"${name}" resolves at a different scope — refusing to delete`);
      capSkills.splice(idx, 1);
    },
    async SetSubagentProfileModel(name: string, ref: string) {
      const skill = capSkills.find((s) => s.name === name);
      if (skill) skill.configuredModel = ref || undefined;
    },
    async SetSubagentProfileEffort(name: string, level: string) {
      const skill = capSkills.find((s) => s.name === name);
      if (skill) skill.configuredEffort = level || undefined;
    },
    async CancelTrySubagentProfile() { },
    async TrySubagentProfile(input: SubagentProfileInput, task: string) {
      if (!task.trim()) throw new Error("task is required");
      if (!input.systemPrompt.trim()) throw new Error("system prompt is required");
      await new Promise((resolve) => setTimeout(resolve, 400));
      return `[mock run of "${input.name || "draft"}"]\n\nTask: ${task}\n\n(This is a dev-mode mock response — the real backend runs an isolated subagent loop against your configured model.)`;
    },
    async SetMCPServerEnabled(name: string, enabled: boolean) {
      capServers = capServers.map((s) =>
        s.name === name
          ? {
            ...s,
            status: enabled ? "connected" : "disabled",
            enabled,
            runtimeState: enabled ? "ready" : "idle",
            tools: enabled ? s.tools || 4 : 0,
            error: undefined,
            authStatus: !enabled && s.transport !== "stdio" ? "possible" : undefined,
            authUrl: !enabled && s.transport !== "stdio" ? s.url : undefined,
          }
          : s,
      );
    },
    async SlashArgs(input: string) {
      // Mirror a slice of the real arg hints so the menu is exercisable in browser dev.
      const from = input.lastIndexOf(" ") + 1;
      const cur = input.slice(from);
      const cmd = input.slice(0, input.indexOf(" ") < 0 ? input.length : input.indexOf(" "));
      const subs: Record<string, { label: string; insert: string; hint: string; descend?: boolean }[]> = {
        "/skill": [
          { label: "list", insert: "list", hint: "list skills" },
          { label: "show", insert: "show ", hint: "show a skill's body", descend: true },
          { label: "enable", insert: "enable ", hint: "enable a disabled skill", descend: true },
          { label: "disable", insert: "disable ", hint: "disable an enabled skill", descend: true },
          { label: "new", insert: "new ", hint: "scaffold a new skill" },
          { label: "paths", insert: "paths", hint: "show discovery paths" },
        ],
        "/hooks": [
          { label: "list", insert: "list", hint: "list active hooks" },
        ],
        "/model": [
          { label: "deepseek/deepseek-v4-flash", insert: "deepseek/deepseek-v4-flash", hint: "current" },
          { label: "deepseek/deepseek-v4-pro", insert: "deepseek/deepseek-v4-pro", hint: "" },
        ],
        "/effort": [
          { label: "auto", insert: "auto", hint: "use the model default" },
          { label: "high", insert: "high", hint: "deepzora reasoning" },
          { label: "max", insert: "max", hint: "maximum reasoning" },
        ],
      };
      const items = (subs[cmd] ?? [])
        .filter((it) => it.label.toLowerCase().startsWith(cur.toLowerCase()))
        .map((it) => ({ label: it.label, insert: it.insert, hint: it.hint, descend: it.descend ?? false }));
      return { items, from };
    },
  } satisfies Partial<AppBindings> & ThisType<AppBindings>;
}
