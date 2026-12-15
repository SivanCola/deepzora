import { useContext } from "react";
import type { TeamReviewField } from "../generated/desktopContract.generated";
import { useT } from "../lib/i18n";
import { TeamDeliveryContext } from "./TeamDelivery";

const labels = {
  agent: "team.member",
  scope: "team.memoryScope",
  operation: "team.approvalAction",
  memoryID: "team.approvalID",
  name: "team.name",
  description: "team.memoryDescription",
  body: "team.memoryBody",
  type: "team.type",
  instructions: "team.instructions",
  role: "team.role",
  folder: "team.folder",
  model: "team.model",
  glyph: "agentPresets.icon",
  color: "team.iconColor",
} as const;

export function TeamApprovalDetails({ fields }: { fields: TeamReviewField[] }) {
  const t = useT();
  const roster = useContext(TeamDeliveryContext)?.team?.roster;
  const describe = ({ key, value }: TeamReviewField) => {
    if (key === "scope")
      return value ? roster?.groups.find((g) => g.id === value)?.name || value : t("team.memoryTeam");
    if (key === "agent") return roster?.agents.find((a) => a.id === value)?.name || value;
    if (key === "type" && (value === "feedback" || value === "user" || value === "project" || value === "reference"))
      return t(`memory.type.${value}`);
    if (key === "operation")
      return t(
        value === "archive"
          ? "team.approvalArchive"
          : fields.some((f) => f.key === "memoryID")
            ? "team.approvalUpdate"
            : "team.approvalAdd",
      );
    return value || t("team.emptyField");
  };
  return (
    <dl className="approval-subject team-review">
      {fields.map(
        (field) =>
          Object.prototype.hasOwnProperty.call(labels, field.key) && (
            <div key={field.key}>
              <dt>{t(labels[field.key as keyof typeof labels])}</dt>
              <dd dir="auto">{describe(field)}</dd>
            </div>
          ),
      )}
    </dl>
  );
}
