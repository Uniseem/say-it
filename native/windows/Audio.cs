using System.Runtime.InteropServices;

namespace SayIt;

internal sealed class Audio : IDisposable
{
    [StructLayout(LayoutKind.Sequential,Pack=2)]
    struct Format
    {
        public ushort Tag,Channels;
        public uint Rate,Bytes;
        public ushort Align,Bits,Extra;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct Header
    {
        public nint Data;
        public uint Size,Recorded;
        public nuint User;
        public uint Flags,Loops;
        public nint Next,Reserved;
    }
    [StructLayout(LayoutKind.Sequential,CharSet=CharSet.Unicode)]
    struct Caps
    {
        public ushort Maker,Product;
        public uint Version;
        [MarshalAs(UnmanagedType.ByValTStr,SizeConst=32)]public string Name;
        public uint Formats;public ushort Channels,Reserved;
    }
    [DllImport("winmm")] static extern uint waveInGetNumDevs();
    [DllImport("winmm")] static extern int waveInGetDevCapsW(nuint id,out Caps caps,uint size);
    [DllImport("winmm")] static extern int waveInOpen(out nint h,uint id,ref Format f,nint cb,nint instance,uint flags);
    [DllImport("winmm")] static extern int waveInPrepareHeader(nint h,nint p,int sz);
    [DllImport("winmm")] static extern int waveInUnprepareHeader(nint h,nint p,int sz);
    [DllImport("winmm")] static extern int waveInAddBuffer(nint h,nint p,int sz);
    [DllImport("winmm")] static extern int waveInStart(nint h);
    [DllImport("winmm")] static extern int waveInReset(nint h);
    [DllImport("winmm")] static extern int waveInStop(nint h);
    [DllImport("winmm")] static extern int waveInClose(nint h);
    private nint device;
    private readonly List<nint> buffers=new();
    private readonly int size=Marshal.SizeOf<Header>();
    private int current;

    public static Dictionary<string,uint> Devices()
    {
        var devices=new Dictionary<string,uint>{{"系统默认",uint.MaxValue}};
        for(uint i=0;i<waveInGetNumDevs();i++)
            if(waveInGetDevCapsW(i,out var v,(uint)Marshal.SizeOf<Caps>())==0)devices[v.Name]=i;
        return devices;
    }
    public Audio(uint id)
    {
        Format f=new(){Tag=1,Channels=1,Rate=16000,Bytes=32000,Align=2,Bits=16};
        static void Check(int result){if(result!=0)throw new IOException("无法使用麦克风，请检查设备及 Windows 隐私设置。");}
        Check(waveInOpen(out device,id,ref f,0,0,0));
        try {
            for(int i=0;i<12;i++){
                var p=Marshal.AllocHGlobal(size+3200);
                Marshal.StructureToPtr(new Header{Data=p+size,Size=3200},p,false);
                buffers.Add(p);
                Check(waveInPrepareHeader(device,p,size));Check(waveInAddBuffer(device,p,size));
            }
            Check(waveInStart(device));
        } catch { Dispose();throw; }
    }
    public void Read(Action<byte[]> add,bool finish=false)
    {
        if(finish) waveInStop(device);
        for(int i=0;i<buffers.Count;i++){
            var p=buffers[current];
            var h=Marshal.PtrToStructure<Header>(p);
            if((h.Flags&1)==0)break;
            if(h.Recorded>0){
                byte[] b=new byte[h.Recorded];
                Marshal.Copy(h.Data,b,0,b.Length);
                add(b);
            }
            if(!finish && waveInAddBuffer(device,p,size)!=0)throw new IOException("输入设备已断开");
            current=(current+1)%buffers.Count;
        }
    }
    public void Dispose()
    {
        if(device==0)return;
        waveInReset(device);
        foreach(var p in buffers){waveInUnprepareHeader(device,p,size);Marshal.FreeHGlobal(p);}
        waveInClose(device); device=0;
    }
}
