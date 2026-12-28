import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { APIRequestError, type APIClient } from "../../api/client";
import { LocaleProvider } from "../../lib/locale";
import { V2PersistenceConflicts, V2RecoveryProvider, useV2PersistenceWarning } from "../recovery-storage";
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
  const user = userEvent.setup();
  const form = within(await screen.findByRole("form", { name: "导出格式？" }));
  await user.click(within(form.getByRole("group", { name: "导出格式？" })).getByRole("radio", { name: "PNG" }));
  await user.click(within(form.getByRole("group", { name: "文件名？" })).getByRole("radio", { name: "自行填写" }));
  const answer = form.getByRole("textbox", { name: "你的回答", description: /文件名？/ });
  await user.tab();
  expect(answer).toHaveFocus();
  await user.keyboard("年度报告");
  await user.click(form.getByRole("button", { name: "提交答复" }));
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
  const open = (canAnswer = true) => {
    const client = { baseURL: "/api/v1", get: async () => pending, submitThreadTurn,
      hasThreadControl: canAnswer, hasSessionMessages: true, hasRunExecution: true } as unknown as APIClient;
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
  await user.click(within(await screen.findByRole("group", { name: "要构建哪个包？" })).getByRole("radio", { name: "cli" }));
  await user.click(within(screen.getByRole("group", { name: "用什么命令验证？" })).getByRole("radio", { name: "自行填写" }));
  await user.type(screen.getByLabelText("你的回答"), "pnpm test");
  pending = [group, later];
  await act(() => first.queries.invalidateQueries());
  await user.type(await screen.findByRole("textbox", { name: "测试哪个包？" }), "packages/web");
  first.unmount();

  const readOnly = open(false);
  const readOnlyScope = await screen.findByRole("group", { name: "要构建哪个包？" });
  for (const option of within(readOnlyScope).getAllByRole("radio")) { expect(option).toBeDisabled(); expect(option).not.toBeChecked(); }
  const readOnlyTarget = screen.getByRole("textbox", { name: "测试哪个包？" });
  expect(readOnlyTarget).toBeDisabled();
  expect(readOnlyTarget).toHaveValue("");
  expect(screen.queryByRole("button", { name: "提交答复" })).not.toBeInTheDocument();
  readOnly.unmount();

  const reopened = open();
  expect(within(await screen.findByRole("group", { name: "要构建哪个包？" })).getByRole("radio", { name: "cli" })).toBeChecked();
  expect(within(screen.getByRole("group", { name: "用什么命令验证？" })).getByRole("radio", { name: "自行填写" })).toBeChecked();
  expect(screen.getByRole("textbox", { name: "测试哪个包？" })).toHaveValue("packages/web");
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
  await waitFor(() => expect(screen.queryByRole("group", { name: "要构建哪个包？" })).not.toBeInTheDocument());
  expect(screen.getByRole("textbox", { name: "测试哪个包？" })).toHaveValue("packages/web");
  expect(Object.values(localStorage).join("")).not.toContain("pnpm test");
  reopened.unmount();

  pending = []; // Another client answered the remaining request while the chat was closed.
  expect(Object.values(localStorage).join("")).toContain("packages/web");
  open();
  await waitFor(() => expect(Object.values(localStorage).join("")).not.toContain("packages/web"));
});

it.each(["here", "another window"])("clears an unsaved conflict after the request is answered in %s", async (where) => {
  const group = { thread_id: "thread-conflict", run_id: "run-1", request_id: "question-1", turn: 1,
    questions: [{ id: "name", question: "文件名？", options: [] }] };
  let pending = [group];
  const client = { baseURL: "/api/v1", get: async () => pending,
    submitThreadTurn: vi.fn(async () => { pending = []; }).mockRejectedValueOnce(new Error("连接中断")),
    hasThreadControl: true, hasSessionMessages: true, hasRunExecution: true } as unknown as APIClient;
  function RecoveryMessages() {
    return <><span>{useV2PersistenceWarning()}</span><V2PersistenceConflicts /></>;
  }
  const open = () => render(<LocaleProvider><QueryClientProvider client={new QueryClient()}>
    <V2RecoveryProvider client={client} scopeID={`answer-conflict-${where}`}>
      <ThreadQuestionCards client={client} threadID={group.thread_id} /><RecoveryMessages />
    </V2RecoveryProvider>
  </QueryClientProvider></LocaleProvider>);
  const view = open();
  const field = await screen.findByRole("textbox", { name: "文件名？" });
  const write = vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => { throw new Error("quota"); });
  try { fireEvent.change(field, { target: { value: "年度报告" } }); } finally { write.mockRestore(); }
  const keep = () => screen.queryByRole("button", { name: "保留本窗口版本" });
  expect(keep()).toBeVisible();
  expect(await screen.findByText(/无法保存本机恢复数据/)).toBeVisible();

  if (where === "here") {
    const submit = screen.getByRole("button", { name: "提交答复" });
    await userEvent.click(submit);
    expect(await screen.findByText("连接中断")).toBeVisible();
    expect(keep()).toBeVisible();
    await userEvent.click(submit);
  } else {
    view.unmount();
    pending = [];
    open();
  }
  await waitFor(() => expect(keep()).not.toBeInTheDocument());
  expect(screen.queryByRole("textbox", { name: "文件名？" })).not.toBeInTheDocument();
  await waitFor(() => expect(screen.queryByText(/无法保存本机恢复数据/)).not.toBeInTheDocument());
});


it("keeps pasted and typed line breaks in normal and custom answers without submitting during composition", async () => {
  const group = { thread_id: "thread-lines", run_id: "run-1", request_id: "question-lines", turn: 1, questions: [
    { id: "notes", question: "两步说明", options: [] },
    { id: "detail", question: "补充内容", options: ["无"] },
  ] };
  let pending = true;
  const submitThreadTurn = vi.fn(async () => { pending = false; });
  const client = { baseURL: "/api/v1", get: async () => pending ? [group] : [], submitThreadTurn,
    hasThreadControl: true, hasRunExecution: true, hasSessionMessages: true } as unknown as APIClient;
  const open = () => render(<LocaleProvider><QueryClientProvider client={new QueryClient()}>
    <V2RecoveryProvider client={client} scopeID="answer-lines">
      <ThreadQuestionCards client={client} threadID={group.thread_id} />
    </V2RecoveryProvider></QueryClientProvider></LocaleProvider>);
  const user = userEvent.setup(), first = open();
  const notes = await screen.findByRole("textbox", { name: "两步说明" });
  await user.click(notes);
  await user.paste("first\n  second");
  await user.click(within(screen.getByRole("group", { name: "补充内容" })).getByRole("radio", { name: "自行填写" }));
  const extra = screen.getByRole("textbox", { name: "你的回答" });
  await user.type(extra, "甲{Shift>}{Enter}{/Shift}乙");
  expect(submitThreadTurn).not.toHaveBeenCalled();
  first.unmount();
  open();
  expect(await screen.findByRole("textbox", { name: "两步说明" })).toHaveValue("first\n  second");
  const restored = screen.getByRole("textbox", { name: "你的回答" });
  expect(restored).toHaveValue("甲\n乙");
  fireEvent.keyDown(restored, { key: "Enter", isComposing: true });
  fireEvent.keyDown(restored, { key: "Enter", keyCode: 229 });
  fireEvent.keyDown(restored, { key: "Enter", repeat: true });
  expect(submitThreadTurn).not.toHaveBeenCalled();
  await user.type(restored, "{Enter}");
  await waitFor(() => expect(submitThreadTurn).toHaveBeenCalledExactlyOnceWith(group.thread_id,
    { version: "thread_message_submission.v1", content: "", question_reply: {
      request_id: group.request_id, answers: { notes: "first\n  second", detail: "甲\n乙" } } }, "question-question-lines"));
});


it("focuses missing answers and clears only answer-related errors on correction", async () => {
  const group = { thread_id: "thread-form", run_id: "run-form", request_id: "question-form", turn: 1, questions: [
    { id: "elements", question: "输出格式？", options: ["PDF"] }, { id: "requestSubmit", question: "备注？" },
  ] };
  const submitThreadTurn = vi.fn().mockRejectedValueOnce(new APIRequestError("invalid question reply", "INVALID_ARGUMENT", 400))
    .mockRejectedValueOnce(new APIRequestError("access denied", "POLICY_DENIED", 403))
    .mockRejectedValueOnce(new Error("连接中断"));
  const client = { get: async () => [group], submitThreadTurn,
    hasThreadControl: true, hasRunExecution: true, hasSessionMessages: true } as unknown as APIClient;
  render(<LocaleProvider><QueryClientProvider client={new QueryClient()}>
    <ThreadQuestionCards client={client} threadID={group.thread_id} />
  </QueryClientProvider></LocaleProvider>);
  const user = userEvent.setup(), choice = await screen.findByRole("radio", { name: "PDF" }), text = screen.getByRole("textbox"),
    submit = screen.getByRole("button", { name: "提交答复" });
  await user.click(submit);
  expect(choice).toHaveFocus(); expect(choice).toHaveAccessibleDescription("请选择一个选项。");
  await user.click(choice);
  await user.type(text, "   {Enter}");
  expect(text).toHaveFocus(); expect(text).toHaveAttribute("aria-invalid", "true");
  expect(text).toHaveAccessibleDescription(/请填写回答。/); expect(submitThreadTurn).not.toHaveBeenCalled();
  await user.type(text, "保留附件");
  expect(text).not.toHaveAttribute("aria-invalid"); expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  await user.keyboard("{Enter}"); expect(await screen.findByRole("alert")).toHaveTextContent("请检查回答后再提交。");
  await user.type(text, "。"); expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(submitThreadTurn).toHaveBeenCalledTimes(1);
  await user.click(submit); expect(await screen.findByText("access denied")).toHaveAttribute("role", "alert");
  await user.type(text, "。"); expect(screen.getByRole("alert")).toHaveTextContent("access denied");
  await user.click(submit); expect(await screen.findByRole("alert")).toHaveTextContent("连接中断");
  await user.type(text, "。"); expect(screen.getByRole("alert")).toHaveTextContent("连接中断");
});


it("selects an answer using the native radio group without submitting until asked", async () => {
  const group = { thread_id: "thread-options", run_id: "run-options", request_id: "question-options", turn: 1,
    questions: [{ id: "format", question: "交付格式？", options: ["PDF", "XLSX"] }] };
  const submitThreadTurn = vi.fn(async () => {});
  const client = { get: async () => [group], submitThreadTurn, hasThreadControl: true, hasRunExecution: true, hasSessionMessages: true } as unknown as APIClient;
  render(<LocaleProvider><QueryClientProvider client={new QueryClient()}><ThreadQuestionCards client={client} threadID={group.thread_id} /></QueryClientProvider></LocaleProvider>);
  const choices = within(await screen.findByRole("group", { name: "交付格式？" }));
  const [pdf, xlsx, custom] = choices.getAllByRole("radio");
  expect(pdf).not.toBeChecked(); expect(xlsx).not.toBeChecked(); expect(custom).not.toBeChecked();
  const user = userEvent.setup();
  await user.tab(); expect(pdf).toHaveFocus();
  await user.keyboard(" "); expect(pdf).toBeChecked();
  await user.keyboard("{ArrowRight}"); expect(xlsx).toBeChecked(); expect(submitThreadTurn).not.toHaveBeenCalled();
  await user.keyboard("{ArrowRight}"); expect(custom).toBeChecked();
  expect(screen.getByRole("textbox", { name: "你的回答" })).toBeVisible();
  await user.keyboard("{ArrowLeft}"); expect(xlsx).toBeChecked(); expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "提交答复" }));
  await waitFor(() => expect(submitThreadTurn).toHaveBeenCalledWith(group.thread_id, { version: "thread_message_submission.v1", content: "", question_reply: { request_id: group.request_id, answers: { format: "XLSX" } } }, "question-question-options"));
});


it("collapses the text editor without validating it or losing a custom draft", async () => {
  const group = { thread_id: "thread-collapse", run_id: "run-collapse", request_id: "question-collapse", turn: 1,
    questions: [{ id: "format", question: "交付格式？", options: ["PDF", "XLSX"] }] };
  const submitThreadTurn = vi.fn(async () => {});
  const client = { get: async () => [group], submitThreadTurn, hasThreadControl: true, hasRunExecution: true, hasSessionMessages: true } as unknown as APIClient;
  render(<LocaleProvider><QueryClientProvider client={new QueryClient()}><ThreadQuestionCards client={client} threadID={group.thread_id} /></QueryClientProvider></LocaleProvider>);
  const form = await screen.findByRole("form", { name: "交付格式？" });
  const choices = within(screen.getByRole("group", { name: "交付格式？" }));
  const pdf = choices.getByRole("radio", { name: "PDF" }), xlsx = choices.getByRole("radio", { name: "XLSX" }), custom = choices.getByRole("radio", { name: "自行填写" });
  const hidden = form.querySelector("textarea")!;
  expect(form).toHaveAttribute("data-expanded", "false"); expect(hidden).toBeDisabled();
  expect(hidden.closest("[data-open]")).toHaveAttribute("inert"); expect(hidden).toHaveAttribute("tabindex", "-1");
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  const user = userEvent.setup(); await user.click(custom);
  expect(form).toHaveAttribute("data-expanded", "true"); expect(hidden).toBeEnabled(); expect(hidden.closest("[data-open]")).not.toHaveAttribute("inert");
  await user.type(screen.getByRole("textbox", { name: "你的回答" }), "保留附件");
  await user.click(pdf); expect(form).toHaveAttribute("data-expanded", "false"); expect(hidden).toBeDisabled(); expect(hidden).not.toBeRequired();
  await user.tab(); expect(hidden).not.toHaveFocus(); expect(submitThreadTurn).not.toHaveBeenCalled();
  await user.click(custom); expect(screen.getByRole("textbox", { name: "你的回答" })).toHaveValue("保留附件");
  await user.click(xlsx); expect(hidden).toBeDisabled(); expect(submitThreadTurn).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "提交答复" }));
  await waitFor(() => expect(submitThreadTurn).toHaveBeenCalledExactlyOnceWith(group.thread_id, { version: "thread_message_submission.v1", content: "", question_reply: { request_id: group.request_id, answers: { format: "XLSX" } } }, "question-question-collapse"));
});
