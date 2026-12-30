/* Optional rebuild of platform icons from the app's own vector mark. */
const fs=require('node:fs');
const sharp=require('sharp');
(async()=>{
    const parts=[];
    for (const [size,type] of [[16,'icp4'],[24,null],[32,'icp5'],[48,null],[64,'icp6'],[128,'ic07'],[256,'ic08'],[512,'ic09'],[1024,'ic10']]) {
        const data=await sharp('ui/mark.svg',{density:1800}).resize(size,size).png().toBuffer();
        if (size<=256) fs.writeFileSync('winres/icon-'+size+'.png',data);
        if (type) {
            const chunk=Buffer.alloc(8);chunk.write(type);chunk.writeUInt32BE(data.length+8,4);parts.push(chunk,data);
        }
    }
    const header=Buffer.alloc(8);header.write('icns');
    const raw=Buffer.concat([header,...parts]);raw.writeUInt32BE(raw.length,4);
    fs.writeFileSync('winres/TokenScope.icns',raw);
})().catch(e=>{console.error(e);process.exitCode=1});
