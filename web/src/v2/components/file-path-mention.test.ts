import { completedFilePath, filePathMention, plainFilePathMention } from "./file-path-mention";

it("splits only the current path into a parent directory and a filename prefix", () => {
  expect(filePathMention("检查 @", 4)).toMatchObject({ from: 3, parent: ".", prefix: "" });
  expect(filePathMention("检查 @src/v2/co 后文", 13)).toMatchObject({ from: 3, to: 13, parent: "src/v2", prefix: "co" });
  expect(filePathMention("@src/", 5)).toMatchObject({ parent: "src", prefix: "" });
  expect(filePathMention("@.", 2)).toMatchObject({ parent: ".", prefix: "." });
});

it("keeps spaces, Unicode and escaped quotes in paths without changing the server path", () => {
  const directory = completedFilePath("资料 目录", true);
  expect(directory).toEqual({ text: '@"资料 目录/"', caret: 8 });
  expect(filePathMention(directory.text, directory.caret)).toMatchObject({ parent: "资料 目录", prefix: "", to: 9 });
  expect(filePathMention('@"资料 目录/说明 文', 12)).toMatchObject({ parent: "资料 目录", prefix: "说明 文" });
  const quote = completedFilePath('has"quote', true);
  expect(filePathMention(quote.text, quote.caret)).toMatchObject({ parent: 'has"quote' });
  expect(completedFilePath("资料 目录/说明 文.md", false).text).toBe('@"资料 目录/说明 文.md" ');
});

it.each([["rich", filePathMention], ["plain", plainFilePathMention]] as const)("keeps @ inside quoted names in %s text", (_, find) => {
  for (const path of ["项目 @home", 'src/has"quote @local', "📁 @ @more/子 目录", "trailing @"]) {
    const completed = completedFilePath(path, true);
    const lead = '查看 @"earlier @" 然后 ';
    expect(find(lead + completed.text, lead.length + completed.caret)).toEqual({
      from: lead.length, to: lead.length + completed.text.length, parent: path, prefix: "",
    });
  }
  const draft = '阅读 @"项目 @home/版本 @v2';
  expect(find(draft, draft.length)).toEqual({ from: 3, to: draft.length, parent: "项目 @home", prefix: "版本 @v2" });
});

it.each(['@"has @" @src/in', '@"broken\n@src/in', 'mail@host @src/in', 'prefix\u3000@src/in'])(
  "recognizes a separate path token in %s", (text) => {
    expect(filePathMention(text, text.length)).toEqual({ from: text.lastIndexOf("@"), to: text.length, parent: "src", prefix: "in" });
  });

it("preserves an earlier marker when the last @ belongs to an unquoted filename", () => {
  const text = "check @src/name@host";
  expect(filePathMention(text, text.length)).toEqual({ from: 6, to: text.length, parent: "src", prefix: "name@host" });
  expect(filePathMention("check name@host", 15)).toBeNull();
});

it.each(["@src/component.ts", '@"资料 目录/说明 文.md"'])
  ("does not complete inside the existing path %s", (text) => {
    expect(filePathMention(text, text.indexOf("/") + 2)).toBeNull();
  });

it.each(["name@example.com", "@../private", "@/root/file", "@C:/file", "@src\\file", "@src//file", "@./file", "@read me", '@"closed"'])
  ("does not interpret %s as an active project path", (text) => expect(filePathMention(text, text.length)).toBeNull());

it.each(["```ts\n@src", "~~~text\n@src", "    @src", "- `@src", "> ```\n> @src", "`unfinished @src", "[label @src](target)"])
  ("protects Markdown code/link text: %s", (text) => {
    const caret = text.indexOf("@src") + 4;
    expect(plainFilePathMention(text, caret)).toBeNull();
  });

it("allows normal text after a completed code span or a closed fence", () => {
  for (const text of ["`code` @src", "```\ncode\n```\n@src", "- Review @src"]) {
    expect(plainFilePathMention(text, text.length)).toMatchObject({ parent: ".", prefix: "src" });
  }
});
