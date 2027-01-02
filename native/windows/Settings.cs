using System.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using System.Text.Json.Nodes;

namespace SayIt;

internal sealed partial class Desktop
{
    private async Task SaveTerm(JsonArray terms)
    {
        var next=Copy();next["Terms"]=terms.DeepClone();
        await api.Save(next);Go("个人词典");
    }
    private void Writing(string target)
    {
        switch(target){
            case "写作与格式":
                Add(Label("主语言"));
                Add(Pick(Languages.Keys,Languages.FirstOrDefault(x=>x.Value==api.Settings["Language"]?.ToString()).Key??Languages.Keys.First(),
                    async s=>await Guard(async()=>{var language=Copy();language["Language"]=Languages[s];await api.Save(language);})));
                Add(Label("写作风格"));
                Add(Pick(api.Styles,config.Style,s=>{config.Style=s;config.Save();}));
                Add(Label("输出格式"));
                Add(Pick(new[]{"纯文本","Markdown"},config.Format,s=>{config.Format=s;config.Save();}));
                Row("全局偏好",api.Local?"本地保存":"自动同步",()=>Go("全局偏好"));
                Row("自定义风格","新建与编辑",()=>Go("自定义风格"));
                if(!api.Local)Row("版本记录","查看与恢复",Versions);break;
            case "全局偏好":
                Add(Label("适用于所有风格。停止输入后自动保存。"));
                var pref=Add(new TextBox{AcceptsReturn=true,Height=160,TextWrapping=TextWrapping.Wrap,Text=prefDraft});
                pref.TextChanged+=(_,_)=>{prefDraft=pref.Text;debounce.Stop();debounce.Start();};
                Actions(Btn(api.Local?"返回":"版本记录",()=>{if(api.Local)Go("写作与格式");else Versions();}),Btn("完成",async()=>{await SavePreference();if(page=="全局偏好"&&prefDraft==Pref)Go("写作与格式");},true));break;
            case "自定义风格":
                if(api.Settings["Styles"] is JsonObject styles)
                    foreach(var s in styles)Row(Service.CustomLabel(s.Value!["Name"]!.ToString()),"编辑",()=>{styleId=s.Key;styleName=s.Value!["Name"]!.ToString();Go("编辑风格");});
                Actions(Btn("新建风格",()=>{styleId=styleName="";Go("编辑风格");},true));break;
            case "编辑风格":
                var name=Add(new TextBox{Header="名称",Text=styleName});
                var text=Add(new TextBox{Header="整理要求",Text=api.Settings["Styles"]?[styleId]?["Instruction"]?.ToString()??"",AcceptsReturn=true,Height=160,TextWrapping=TextWrapping.Wrap});
                var v=Copy();var custom=v["Styles"] as JsonObject??new JsonObject();
                if(v["Styles"]==null)v["Styles"]=custom;
                if(styleId!="")Add(Btn("删除风格",async()=>{
                    if(await Confirm("删除风格？","其他设备也会移除这个风格。","删除"))
                        await Guard(async()=>{custom.Remove(styleId);await api.Save(v);if(config.Style==Service.CustomLabel(styleName)){config.Style="正式";config.Save();}Go("自定义风格");});
                }));
                Actions(Btn("取消",()=>Go("自定义风格")),Btn(api.Local?"保存到本机":"保存并同步",async()=>await Guard(async()=>{
                    string n=name.Text.Trim();
                    if(n==""||text.Text.Trim()==""||n!=styleName&&api.Styles.Contains(n)){Status("请填写不重复的名称和整理要求。",true);return;}
                    custom[styleId==""?Guid.NewGuid().ToString():styleId]=new JsonObject{["Name"]=n,["Instruction"]=text.Text};
                    await api.Save(v);config.Style=Service.CustomLabel(n);config.Save();Go("写作与格式");
                }),true));break;
            case "个人词典":
                var terms=Copy()["Terms"] as JsonArray??new();
                Add(Label($"{terms.Count} / 200 个词条"));
                Add(new ProgressBar{Maximum=200,Value=terms.Count});
                var query=Add(new TextBox{PlaceholderText="搜索词条"});
                var disabled=Add(new CheckBox{Content="只看已停用"});
                if(api.Local)Add(Label(api.AgentStatus));
                Actions(Btn(api.Local?"检查学习进度":"学习记录",Learning),Btn("添加词条",()=>Term(terms,null),true));
                var list=Add(new StackPanel{Spacing=5});
                void Filter(){
                    list.Children.Clear();
                    foreach(var term in terms.OfType<JsonObject>()){
                        string word=term["Word"]!.ToString();bool enabled=term["Enabled"]!.GetValue<bool>();
                        if(!word.Contains(query.Text,StringComparison.OrdinalIgnoreCase)||disabled.IsChecked==true&&enabled)continue;
                        var button=Btn(word+"      "+(enabled?"已启用":"已停用"),()=>Term(terms,term));
                        button.HorizontalContentAlignment=HorizontalAlignment.Left;list.Children.Add(button);
                    }
                    if(list.Children.Count==0)list.Children.Add(Label("没有匹配的词条。"));
                }
                query.TextChanged+=(_,_)=>Filter();disabled.Click+=(_,_)=>Filter();Filter();break;
            case "同步冲突":
                Add(Label("其他设备已修改设置。请在最新版本上重新应用风格或词条操作。"));
                Add(Label("服务端偏好"));Add(Label(Pref));
                var merged=Add(new TextBox{Header="本机偏好",Text=prefDraft,AcceptsReturn=true,Height=140});
                Actions(Btn("使用服务端版本",()=>{prefDraft=Pref;page="";Go("写作与格式");}),
                    Btn("保存合并偏好",async()=>{prefDraft=merged.Text;page="";await SavePreference();if(page=="")Go("写作与格式");},true));break;
        }
    }
    private async void Term(JsonArray terms,JsonObject? term)
    {
        var revision=Rev;
        string old=term?["Word"]?.ToString()??"";
        var stack=new StackPanel{Spacing=12};
        var word=new TextBox{Header="正确拼写",Text=old};
        var enabled=new ToggleSwitch{Header="启用词条",IsOn=term?["Enabled"]?.GetValue<bool>()??true};
        stack.Children.Add(word);stack.Children.Add(enabled);
        if(terms.Count>=200)stack.Children.Add(Label("超过 200 条时自动压缩，手动词条也会参与。"));
        var dialog=new ContentDialog{XamlRoot=nav.XamlRoot,Title=old==""?"添加词条":"词条详情",Content=stack,PrimaryButtonText="保存",CloseButtonText="取消",SecondaryButtonText=term==null?"":"删除"};
        var result=await dialog.ShowAsync();
        if(result==ContentDialogResult.None)return;
        if(result==ContentDialogResult.Secondary){
            if(!await Confirm("删除词条？","所有设备都将移除此词条。","删除"))return;
            terms.Remove(term);
        }else{
            string next=word.Text.Trim();
            if(next==""||next.EnumerateRunes().Count()>100||terms.Any(t=>t!=term&&t?["Word"]?.ToString()==next)){Status("词条已存在或长度不在 1 到 100 个字符之间。",true);return;}
            var row=term??new JsonObject();
            row["Word"]=next;row["Enabled"]=enabled.IsOn;
            if(term==null)terms.Add(row);
        }
        if(revision!=Rev){Go("个人词典");Status("词典刚刚更新，请重新保存。",true);return;}
        await Guard(()=>SaveTerm(terms));
    }
    private async void Learning()=>await Guard(async()=>{
        if(api.Local){await api.Review(retry:true);Go("个人词典");return;}
        var state=await api.Call("models");
        Status("每完成 10 次选区修改复核一次。"+(state?["Agent"]?.ToString()??"").Replace("\u00b7","  "));
    });
    private async void Versions()=>await Guard(async()=>{
        var history=await api.Call("versions");
        Go("版本记录");
        Add(Label("恢复会创建新的设置版本。"));
        if(history is not JsonArray rows||rows.Count==0){Add(Label("暂无历史版本。"));return;}
        foreach(var r in rows){
            Add(Label("版本 "+r!["Rev"]+"    "+r["Device"]));
            Add(Label(r["Preferences"]?.ToString()??""));
            foreach(var key in new[]{"Preferences","Styles"}){
                Add(Btn(key=="Styles"?"恢复全部风格":"恢复偏好",async()=>{
                    if(!await Confirm("恢复此版本？","原有内容仍可从版本记录查看。","恢复"))return;
                    await Guard(async()=>{var next=Copy();next[key]=r[key]?.DeepClone();await api.Save(next);prefDraft=Pref;Go("写作与格式");});
                }));
            }
        }
    });
}
