import { useState } from "react";
import { Button, Checkbox, Group, List, Modal, Stack, Text } from "@mantine/core";
import { useConfirmRequest, type ConfirmRequest } from "../lib/confirm";
import { ReturnFocus } from "./ReturnFocus";

/** Shows the question asked by confirmAction. Mounted once, next to the notifications. */
export function ConfirmHost() {
  const request = useConfirmRequest();
  // Mounted only while asking: its Escape listener must run after those of the windows below it.
  return request && <ConfirmDialog key={request.id} request={request} />;
}

function ConfirmDialog({ request }: { request: ConfirmRequest }) {
  const [checked, setChecked] = useState(false);
  return (
    <>
      <ReturnFocus />
      <Modal opened onClose={() => request.settle(null)} title={<Text fw={650} className="wrap">{request.title}</Text>} zIndex={400} transitionProps={{ duration: 0 }} withCloseButton={false}>
        <Stack>
          {request.message && <Text size="sm" className="wrap">{request.message}</Text>}
          {request.items && <List size="sm" spacing="xs">{request.items.map((i) => <List.Item key={i} className="wrap">{i}</List.Item>)}</List>}
          {request.checkbox && <Checkbox classNames={{ labelWrapper: "wrap" }} label={request.checkbox} checked={checked} onChange={(e) => setChecked(e.currentTarget.checked)} />}
          <Group justify="flex-end">
            <Button variant="default" data-autofocus onClick={() => request.settle(null)}>Cancel</Button>
            <Button color={request.danger ? "red" : undefined} onClick={() => request.settle({ checked })}>{request.action}</Button>
          </Group>
        </Stack>
      </Modal>
    </>
  );
}
