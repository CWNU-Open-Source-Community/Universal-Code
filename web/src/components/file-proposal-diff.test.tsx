import { loader, type Monaco } from "@monaco-editor/react";
import { render, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import { FileProposalDiff } from "./file-proposal-diff";

it("detaches and disposes only the unmounted proposal's models before releasing its diff editor", async () => {
  // Use the actual React wrapper so its passive cleanup runs in the same order as in the app.
  const events: string[] = [];
  const createDiffEditor = vi.fn(() => {
    let current: unknown = null;
    return {
      getModel: () => current,
      setModel(model: unknown) {
        current = model;
        if (model === null) events.push("detach");
      },
      updateOptions() {},
      dispose() { events.push("editor"); },
    };
  });
  loader.config({ monaco: {
    Uri: { parse: (path: string) => path },
    editor: {
      createDiffEditor,
      getModel: () => null,
      createModel: (text: string) => ({ dispose() { events.push(text); } }),
      setTheme() {},
    },
  } as unknown as Monaco });
  const preview = (id: string) => <StrictMode>
    <FileProposalDiff original={`original ${id}`} modified={`modified ${id}`} />
  </StrictMode>;
  const first = render(preview("A"));
  const second = render(preview("B"));
  await waitFor(() => expect(createDiffEditor).toHaveBeenCalledTimes(2));
  expect(events).toEqual([]);
  first.unmount();
  expect(events).toEqual(["detach", "original A", "modified A", "editor"]);
  const reopened = render(preview("A"));
  await waitFor(() => expect(createDiffEditor).toHaveBeenCalledTimes(3));
  reopened.unmount();
  second.unmount();
  expect(events).toEqual([
    "detach", "original A", "modified A", "editor",
    "detach", "original A", "modified A", "editor",
    "detach", "original B", "modified B", "editor",
  ]);
});
