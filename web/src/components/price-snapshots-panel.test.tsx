import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../api/client";
import { PriceSnapshotsSection } from "./price-snapshots-panel";

function mount(hasControl: boolean, hasModelControl = hasControl) {
  const listPriceSnapshots = vi.fn().mockResolvedValue({
    items: ["current", "previous"].map((id, index) => ({ id, valid_from: "2026-09-01T00:00:00Z",
      valid_until: "2027-01-01T00:00:00Z", currency: "USD", entry_count: 1,
      entries: [{ provider: "Acme", model: `model/${id}`,
        input_per_million_micros: 500_000 + 250_000 * index, output_per_million_micros: 3_000_000 }] })),
  });
  const importPriceSnapshot = vi.fn().mockResolvedValue({ id: "next" });
  const client = { hasControl, hasModelControl, listPriceSnapshots, importPriceSnapshot } as unknown as APIClient;
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <PriceSnapshotsSection client={client} />
  </QueryClientProvider>);
  return { listPriceSnapshots, importPriceSnapshot };
}

it.each([[false, false], [true, false], [false, true]])("loads historical prices on demand without import when a permission is missing (%s/%s)", async (control, models) => {
  const user = userEvent.setup();
  const { listPriceSnapshots } = mount(control, models);
  expect(listPriceSnapshots).not.toHaveBeenCalled();
  const trigger = screen.getByRole("button", { name: "Model pricing" });
  await user.click(trigger);
  expect(await screen.findByText("Acme / model/current")).toBeVisible();
  expect(screen.getByText("0.5")).toBeVisible();
  await user.selectOptions(screen.getByRole("combobox", { name: "Price table" }), "previous");
  expect(screen.getByText("Acme / model/previous")).toBeVisible();
  expect(screen.getByText("0.75")).toBeVisible();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Import price table" })).not.toBeInTheDocument();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
});

it("retries a failed list and shows the existing price table without claiming it replaced current prices", async () => {
  const user = userEvent.setup();
  const { listPriceSnapshots, importPriceSnapshot } = mount(true);
  listPriceSnapshots.mockRejectedValueOnce(new Error("Offline"));
  importPriceSnapshot.mockResolvedValueOnce({ id: "previous", replayed: true });
  await user.click(screen.getByRole("button", { name: "Model pricing" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Offline");
  await user.click(screen.getByRole("button", { name: "Retry" }));
  expect(await screen.findByText("Acme / model/current")).toBeVisible();
  expect(screen.getByRole("combobox", { name: "Price table" })).toHaveFocus();
  const document = '{"id":"previous"}';
  fireEvent.change(screen.getByRole("textbox", { name: "Pricing document" }), { target: { value: document + "\n" } });
  await user.click(screen.getByRole("button", { name: "Import price table" }));
  expect(await screen.findByText(/Current pricing is unchanged/u)).toBeVisible();
  expect(importPriceSnapshot).toHaveBeenCalledWith({ version: "price_snapshot.v1", document }, expect.any(String));
  expect(screen.getByRole("combobox", { name: "Price table" })).toHaveValue("previous");
});

it("keeps a failed document editable and rejects oversized imports without truncation", async () => {
  const user = userEvent.setup();
  const { importPriceSnapshot } = mount(true);
  importPriceSnapshot.mockRejectedValueOnce(new Error("Invalid entry"));
  await user.click(screen.getByRole("button", { name: "Model pricing" }));
  const text = screen.getByRole("textbox", { name: "Pricing document" });
  const submit = screen.getByRole("button", { name: "Import price table" });
  fireEvent.change(text, { target: { value: "价".repeat(22_000) } });
  expect(submit).toBeDisabled();
  expect(importPriceSnapshot).not.toHaveBeenCalled();
  const document = '{"id":"current"}';
  fireEvent.change(text, { target: { value: document } });
  await user.click(submit);
  expect(await screen.findByRole("alert")).toHaveTextContent("Invalid entry");
  expect(text).toHaveValue(document);
  await user.click(submit);
  expect(await screen.findByText("Prices imported.")).toBeVisible();
  expect(text).toHaveValue("");
  expect(importPriceSnapshot).toHaveBeenCalledWith({ version: "price_snapshot.v1", document }, expect.any(String));
});

it("previews a local JSON file without importing or rounding the source prices", async () => {
  const user = userEvent.setup();
  const { importPriceSnapshot } = mount(true);
  await user.click(screen.getByRole("button", { name: "Model pricing" }));
  const input = screen.getByRole("dialog").querySelector<HTMLInputElement>('input[type="file"]')!;
  const text = screen.getByRole("textbox", { name: "Pricing document" });
  const button = screen.getByRole("button", { name: "Import price table" });
  const file = (contents: string) => {
    const blob = new File([contents], "prices.json", { type: "application/json" });
    Object.defineProperty(blob, "arrayBuffer", { value: async () => new TextEncoder().encode(contents).buffer });
    return blob;
  };
  const document = '{"amount":9007199254740993}';
  await user.upload(input, file(document));
  await waitFor(() => expect(text).toHaveValue(document));
  await user.upload(input, file("x".repeat(65537)));
  expect(await screen.findByRole("alert")).toHaveTextContent("64 KiB");
  expect(button).toBeDisabled();
  expect(text).toHaveValue(document);
  await user.upload(input, file("not json"));
  expect(await screen.findByRole("alert")).toHaveTextContent("UTF-8 JSON");
  expect(text).toHaveValue(document);
  await user.upload(input, file(document));
  await waitFor(() => expect(button).toBeEnabled());
  expect(importPriceSnapshot).not.toHaveBeenCalled();
  await user.click(button);
  await waitFor(() => expect(importPriceSnapshot).toHaveBeenCalledExactlyOnceWith(
    { version: "price_snapshot.v1", document }, expect.any(String)));
});
