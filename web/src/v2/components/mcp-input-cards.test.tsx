import type { ReactElement } from "react";
import type { RenderOptions } from "@testing-library/react";
import { LocaleProvider } from "../../lib/locale";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render as renderComponent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { APIClient } from "../../api/client";
import type { MCPInput } from "../../api/mcp-inputs";
import { MCPInputCards } from "./mcp-input-cards";
function renderInputs(overrides: Partial<MCPInput> = {}, hasExtensionControl = true) {
 const input: MCPInput = { id:"input-1",run_id:"run-1",server_id:"server-1",server_name:"Reviewed server",method:"tools/call",message:"Choose a project",mode:"form",expires_at:new Date(Date.now()+60000).toISOString(),
   fields:[{name:"project",title:"Project",description:"Project that will own the report",type:"string",required:true,enum:["blue","green"],enum_titles:["Blue","Green"],default:"blue"}],...overrides };
 const get=vi.fn().mockResolvedValue({version:"mcp-input.v1",items:[input]});
 const respondMCPInput=vi.fn().mockImplementation(async()=>{get.mockResolvedValue({version:"mcp-input.v1",items:[]});return {accepted:true}});
 const client={get,respondMCPInput,hasControl:true,hasExtensionControl} as unknown as APIClient;
 const queryClient=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const {container}=render(<QueryClientProvider client={queryClient}><MCPInputCards client={client} runID="run-1" /></QueryClientProvider>);
 return {container,get,respondMCPInput,queryClient};
}
it("shows default selection and sends a single explicit answer",async()=>{
 const {container,get,respondMCPInput,queryClient}=renderInputs();
 const form = await screen.findByRole("form", { name: "Choose a project" });
 expect(form).toHaveTextContent("Reviewed server · server-1 · tools/call");
 const select = screen.getByRole("combobox", { name: "Project（必填）", description: "Project that will own the report" });
 expect(select).toBeRequired();
 expect(select).toHaveValue("blue");
 get.mockReturnValueOnce(new Promise(() => {})); // The follow-up read can still be in flight after accepting.
 await userEvent.selectOptions(select,"green");await userEvent.click(screen.getByRole("button",{name:"提交答复"}));
 await waitFor(()=>expect(respondMCPInput).toHaveBeenCalledOnce());
 expect(respondMCPInput).toHaveBeenCalledWith("run-1","input-1",{version:"mcp-input.v1",action:"accept",content:{project:"green"}});
 expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
 await waitFor(()=>expect(container).toBeEmptyDOMElement());
});
it("shows external host and manual link without visiting or answering automatically",async()=>{
 const {respondMCPInput,get}=renderInputs({mode:"url",fields:null,url:"https://auth.example/authorize?state=private",host:"auth.example"});
 const link=await screen.findByRole("link",{name:"前往 auth.example 授权"});
 expect(link).toHaveAttribute("href","https://auth.example/authorize?state=private");expect(link).toHaveAttribute("rel","noopener noreferrer");expect(link).toHaveTextContent("auth.example");
 expect(respondMCPInput).not.toHaveBeenCalled();expect(get).toHaveBeenCalledWith("/runs/run-1/mcp-inputs",{},expect.any(AbortSignal));
 await userEvent.click(screen.getByRole("button",{name:"已完成"}));
 expect(respondMCPInput).toHaveBeenCalledWith("run-1","input-1",{version:"mcp-input.v1",action:"accept"});
});
it.each(["拒绝提供","取消交互"])("%s sends no form content",async(label)=>{
 const {respondMCPInput}=renderInputs();await userEvent.click(await screen.findByRole("button",{name:label}));
 expect(respondMCPInput).toHaveBeenCalledWith("run-1","input-1",{version:"mcp-input.v1",action:label==="拒绝提供"?"decline":"cancel"});
});
it("does not silently round an integer answer", async () => {
 const {respondMCPInput}=renderInputs({fields:[{name:"amount",title:"Amount",type:"integer",required:true}]});
 await userEvent.type(await screen.findByRole("spinbutton"),"9007199254740993");
 await userEvent.click(screen.getByRole("button",{name:"提交答复"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("精确表示");expect(respondMCPInput).not.toHaveBeenCalled();
 await userEvent.click(screen.getByRole("button",{name:"拒绝提供"}));
 expect(respondMCPInput).toHaveBeenCalledWith("run-1","input-1",{version:"mcp-input.v1",action:"decline"});
});

it("does not reuse another API client request or answer", async () => {
 const first = {id:"same-id",run_id:"run-1",server_id:"server-1",server_name:"First host",method:"tools/call",message:"Private first question",mode:"form",expires_at:new Date(Date.now()+60000).toISOString(),fields:[]} satisfies MCPInput;
 const oldClient={get:vi.fn().mockResolvedValue({version:"mcp-input.v1",items:[first]}),respondMCPInput:vi.fn(),hasControl:true,hasExtensionControl:true} as unknown as APIClient;
 const newClient={get:vi.fn().mockReturnValue(new Promise(()=>{})),respondMCPInput:vi.fn(),hasControl:true,hasExtensionControl:true} as unknown as APIClient;
 const queries=new QueryClient({defaultOptions:{queries:{retry:false,staleTime:60000}}});
 const {rerender}=render(<QueryClientProvider client={queries}><MCPInputCards client={oldClient} runID="run-1" /></QueryClientProvider>);
 await screen.findByText("Private first question");
 rerender(<QueryClientProvider client={queries}><MCPInputCards client={newClient} runID="run-1" /></QueryClientProvider>);
 expect(screen.queryByText("Private first question")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"提交答复"})).not.toBeInTheDocument();
 expect(newClient.respondMCPInput).not.toHaveBeenCalled();
});
it.each(["form", "url"] as const)("requires extension control for %s requests even when run control is available", async (mode) => {
 renderInputs(mode === "url" ? { mode, url: "https://auth.example/", host: "auth.example", fields: null } : {}, false);
 expect(await screen.findByRole("button", { name: mode === "url" ? "已完成" : "提交答复" })).toBeDisabled();
 if (mode === "form") expect(screen.getByRole("combobox")).toBeDisabled();
 expect(screen.getByRole("button",{name:"拒绝提供"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"取消交互"})).toBeDisabled();
});

function render(ui: ReactElement, options?: RenderOptions) {
 localStorage.setItem("universal-code.locale.v1", "zh-CN");
 const Wrapper=options?.wrapper;
 return renderComponent(ui, {...options, wrapper: ({children}) => <LocaleProvider>{Wrapper ? <Wrapper>{children}</Wrapper> : children}</LocaleProvider>});
}
