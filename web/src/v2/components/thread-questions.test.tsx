import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { APIClient } from "../../api/client";
import { LocaleProvider } from "../../lib/locale";
import { ThreadQuestionCards } from "./thread-questions";

it("submits selected and free answers together under the original chat and request", async () => {
  const group = { thread_id: "thread-a", run_id: "run-a", request_id: "call-a", turn: 2, questions: [
    { id: "format", question: "导出格式？", options: ["PDF", "PNG"] },
    { id: "title", question: "文件名？", options: ["报告"] },
  ] };
  let pending = true;
  const submitThreadTurn = vi.fn(async () => { pending = false; });
  const client = { get: vi.fn(async () => pending ? [group] : []), submitThreadTurn,
    hasThreadControl: true, hasSessionMessages: true, hasRunExecution: true } as unknown as APIClient;
  render(<LocaleProvider><QueryClientProvider client={new QueryClient()}><ThreadQuestionCards threadID="thread-a" client={client} /></QueryClientProvider></LocaleProvider>);
  await userEvent.selectOptions(await screen.findByLabelText("导出格式？"), "PNG");
  await userEvent.selectOptions(screen.getByLabelText("文件名？"), "自行填写");
  await userEvent.type(screen.getByLabelText("你的回答"), "年度报告");
  await userEvent.click(screen.getByRole("button", { name: "提交答复" }));
  expect(submitThreadTurn).toHaveBeenCalledWith("thread-a", { version: "thread_message_submission.v1", content: "",
    question_reply: { request_id: "call-a", answers: { format: "PNG", title: "年度报告" } } }, "question-call-a");
  await waitFor(() => expect(screen.queryByText("导出格式？")).not.toBeInTheDocument());
});
