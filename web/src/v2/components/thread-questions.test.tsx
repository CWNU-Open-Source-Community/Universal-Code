import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { APIClient } from "../../api/client";
import { LocaleProvider } from "../../lib/locale";
import { V2RecoveryProvider } from "../recovery-storage";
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

it("restores unsubmitted answers for each pending request after reconnecting to the chat", async () => {
  const group = { thread_id: "thread-code", run_id: "run-code", request_id: "call-build", turn: 2, questions: [
    { id: "scope", question: "要构建哪个包？", options: ["web", "cli"] },
    { id: "command", question: "用什么命令验证？", options: ["npm test"] },
  ] };
  const later = { ...group, request_id: "call-tests", turn: 3, questions: [{ id: "scope", question: "测试哪个包？", options: [] }] };
  let pending = [group];
  const submitThreadTurn = vi.fn(async () => { pending = [later]; }).mockRejectedValueOnce(new Error("连接中断"));
  const open = () => {
    const client = { baseURL: "/api/v1", get: async () => pending, submitThreadTurn,
      hasThreadControl: true, hasSessionMessages: true, hasRunExecution: true } as unknown as APIClient;
    const queries = new QueryClient();
    const view = render(<LocaleProvider><QueryClientProvider client={queries}>
      <V2RecoveryProvider client={client} scopeID="question-recovery">
        <ThreadQuestionCards threadID={group.thread_id} client={client} />
      </V2RecoveryProvider>
    </QueryClientProvider></LocaleProvider>);
    return { ...view, queries };
  };
  const user = userEvent.setup();
  const first = open();
  await user.selectOptions(await screen.findByLabelText("要构建哪个包？"), "cli");
  await user.selectOptions(screen.getByLabelText("用什么命令验证？"), "自行填写");
  await user.type(screen.getByLabelText("你的回答"), "pnpm test");
  pending = [group, later];
  await act(() => first.queries.invalidateQueries());
  await user.type(await screen.findByLabelText("测试哪个包？"), "packages/web");
  first.unmount();

  const reopened = open();
  expect(await screen.findByLabelText("要构建哪个包？")).toHaveDisplayValue("cli");
  expect(screen.getByLabelText("用什么命令验证？")).toHaveDisplayValue("自行填写");
  expect(screen.getByLabelText("测试哪个包？")).toHaveValue("packages/web");
  const command = screen.getByLabelText("你的回答");
  expect(command).toHaveValue("pnpm test");
  expect(submitThreadTurn).not.toHaveBeenCalled();
  await user.type(command, "{Enter}");
  expect(await screen.findByRole("alert")).toHaveTextContent("连接中断");
  expect(command).toHaveValue("pnpm test");
  await user.type(command, " cli{Enter}");
  expect(submitThreadTurn).toHaveBeenCalledTimes(2);
  expect(submitThreadTurn).toHaveBeenLastCalledWith(group.thread_id, {
    version: "thread_message_submission.v1", content: "",
    question_reply: { request_id: group.request_id, answers: { scope: "cli", command: "pnpm test cli" } },
  }, "question-call-build");
  await waitFor(() => expect(screen.queryByLabelText("要构建哪个包？")).not.toBeInTheDocument());
  expect(screen.getByLabelText("测试哪个包？")).toHaveValue("packages/web");
  expect(Object.values(localStorage).join("")).not.toContain("pnpm test");
  reopened.unmount();

  pending = []; // Another client answered the remaining request while the chat was closed.
  expect(Object.values(localStorage).join("")).toContain("packages/web");
  open();
  await waitFor(() => expect(Object.values(localStorage).join("")).not.toContain("packages/web"));
});
