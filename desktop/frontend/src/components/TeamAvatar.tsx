import { AgentPresetIcon } from "./AgentPresetIcon";

export function TeamAvatar({ name, icon, image, color }: {
  name: string;
  icon?: string;
  image?: string;
  color?: string;
}) {
  if (icon || image || color || !name.trim()) return <AgentPresetIcon icon={icon} image={image} color={color} />;
  return <span className="team-avatar" aria-hidden="true">{Array.from(name.trim())[0].toUpperCase()}</span>;
}
