import { Badge } from "@mantine/core";
import type { Status } from "../api/types";
import { statusColor, statusLabel } from "../lib/status";

export function StatusBadge({ status }: { status: Status }) {
  return (
    <Badge color={statusColor[status]} variant="light">
      {statusLabel[status]}
    </Badge>
  );
}
