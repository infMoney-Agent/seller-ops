import { readFile } from 'node:fs/promises';
import { join } from 'node:path';

export const runtime = 'nodejs';

const ASSETS: Record<string, { fileName: string; contentType: string; attachment?: boolean }> = {
  'seller-ops-extension.zip': {
    fileName: 'seller-ops-extension.zip',
    contentType: 'application/zip',
    attachment: true
  },
  'seller-ops-extension.json': {
    fileName: 'seller-ops-extension.json',
    contentType: 'application/json; charset=utf-8'
  }
};

export async function GET(_request: Request, { params }: { params: Promise<{ asset: string }> }) {
  const { asset } = await params;
  const spec = ASSETS[asset];
  if (!spec) {
    return Response.json(
      { reason: 'NOT_FOUND', message: '未找到扩展安装包资源。' },
      { status: 404 }
    );
  }

  try {
    const content = await readFile(join(process.cwd(), 'public', 'downloads', spec.fileName));
    const headers: Record<string, string> = {
      'Content-Type': spec.contentType,
      'Cache-Control': 'no-store'
    };
    if (spec.attachment) {
      headers['Content-Disposition'] = `attachment; filename="${spec.fileName}"`;
    }
    return new Response(content, { status: 200, headers });
  } catch {
    return Response.json(
      { reason: 'ASSET_MISSING', message: '扩展安装包尚未构建，请运行 npm run ext:pack。' },
      { status: 404 }
    );
  }
}
