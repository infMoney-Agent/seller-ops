import PageContainer from '@/components/layout/page-container';
import {
  MembersPanel,
  type Member,
  type Invitation,
  type CompanyInfo,
  type JoinRequest
} from '@/features/auth/members-panel';
import { backendFetch, backendFetchOptional, requireSession } from '@/lib/backend';

export default async function MembersPage() {
  const session = await requireSession();
  const owner = session.role === 'owner';
  const [members, invitations, company, joinRequests] = await Promise.all([
    backendFetch<Member[]>('/api/users'),
    owner ? backendFetch<Invitation[]>('/api/invitations') : [],
    backendFetchOptional<CompanyInfo>('/api/auth/company'),
    owner ? backendFetchOptional<JoinRequest[]>('/api/auth/join-requests') : null
  ]);
  const registrationEnabled = company !== null;
  return (
    <PageContainer pageTitle='公司成员'>
      <MembersPanel
        members={members}
        invitations={invitations}
        owner={owner}
        company={company}
        joinRequests={joinRequests ?? []}
        registrationEnabled={registrationEnabled}
      />
    </PageContainer>
  );
}
