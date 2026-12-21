<div align="center">

<img width="1289" height="725" alt="EXPO" src=".github/assets/expo.png" />

<h1>EXPO Server</h1>

<b>교원 연수 및 박람회 사전 신청, 등록 서비스</b>

<br/>

<img alt="Repo size" src="https://img.shields.io/github/repo-size/School-of-Company/Expo-Server-V2?style=flat-square" />
<img alt="Last commit" src="https://img.shields.io/github/last-commit/School-of-Company/Expo-Server-V2?style=flat-square&color=red" />
<img alt="Top language" src="https://img.shields.io/github/languages/top/School-of-Company/Expo-Server-V2?style=flat-square" />

</div>

<br/>

EXPO는 교원 연수와 박람회의 사전 신청부터 현장 등록까지 한 번에 처리하는 서비스입니다. 참가자는 박람회와 연수 프로그램을 신청하고 QR로 입장하며, 운영자는 신청 현황과 출석을 관리합니다. 이 저장소는 EXPO 서버 전체를 담은 모노레포입니다.

<br/>

<div align="center">

<h3>Services</h3>

<table>
  <tr>
    <th width="90">구분</th>
    <th width="150">서비스</th>
    <th width="260">역할</th>
    <th width="220">스택</th>
  </tr>
  <tr>
    <td rowspan="2" align="center"><b>입구</b></td>
    <td><a href="gateway"><b>gateway</b></a></td>
    <td>인증과 라우팅</td>
    <td><img alt="NestJS" src="https://img.shields.io/badge/NestJS-E0234E?style=flat-square&logo=nestjs&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="config"><b>config</b></a></td>
    <td>설정 서버</td>
    <td><img alt="NestJS" src="https://img.shields.io/badge/NestJS-E0234E?style=flat-square&logo=nestjs&logoColor=white" /></td>
  </tr>
  <tr>
    <td rowspan="5" align="center"><b>도메인</b></td>
    <td><a href="user"><b>user</b></a></td>
    <td>회원과 참가자</td>
    <td><img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=flat-square&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=flat-square&logo=springboot&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="expo"><b>expo</b></a></td>
    <td>박람회 정보</td>
    <td><img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=flat-square&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=flat-square&logo=springboot&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="application"><b>application</b></a></td>
    <td>신청과 등록</td>
    <td><img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=flat-square&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=flat-square&logo=springboot&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="attendance"><b>attendance</b></a></td>
    <td>출석과 QR 입장</td>
    <td><img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=flat-square&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=flat-square&logo=springboot&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="form"><b>form</b></a></td>
    <td>신청 문항</td>
    <td><img alt="NestJS" src="https://img.shields.io/badge/NestJS-E0234E?style=flat-square&logo=nestjs&logoColor=white" /></td>
  </tr>
  <tr>
    <td rowspan="3" align="center"><b>지원</b></td>
    <td><a href="notification"><b>notification</b></a></td>
    <td>문자 알림</td>
    <td><img alt="NestJS" src="https://img.shields.io/badge/NestJS-E0234E?style=flat-square&logo=nestjs&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="excel"><b>excel</b></a></td>
    <td>엑셀 내보내기</td>
    <td><img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=flat-square&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=flat-square&logo=springboot&logoColor=white" /></td>
  </tr>
  <tr>
    <td><a href="spo"><b>spo</b></a></td>
    <td>박람회 생성 도우미 "스포"</td>
    <td><img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=flat-square&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=flat-square&logo=springboot&logoColor=white" /></td>
  </tr>
  <tr>
    <td rowspan="1" align="center"><b>운영</b></td>
    <td><a href="monitoring"><b>monitoring</b></a></td>
    <td>모니터링</td>
    <td><img alt="Rust" src="https://img.shields.io/badge/Rust-000000?style=flat-square&logo=rust&logoColor=white" /></td>
  </tr>
</table>

<br/>

<h3>Tech Stack</h3>

<img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-7F52FF?style=for-the-badge&logo=kotlin&logoColor=white" /> <img alt="Spring Boot" src="https://img.shields.io/badge/Spring%20Boot-6DB33F?style=for-the-badge&logo=springboot&logoColor=white" /> <img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-3178C6?style=for-the-badge&logo=typescript&logoColor=white" /> <img alt="NestJS" src="https://img.shields.io/badge/NestJS-E0234E?style=for-the-badge&logo=nestjs&logoColor=white" /> <img alt="Rust" src="https://img.shields.io/badge/Rust-000000?style=for-the-badge&logo=rust&logoColor=white" />

<img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-4169E1?style=for-the-badge&logo=postgresql&logoColor=white" /> <img alt="Apache Kafka" src="https://img.shields.io/badge/Apache%20Kafka-231F20?style=for-the-badge&logo=apachekafka&logoColor=white" /> <img alt="Redis" src="https://img.shields.io/badge/Redis-FF4438?style=for-the-badge&logo=redis&logoColor=white" /> <img alt="GitHub Actions" src="https://img.shields.io/badge/GitHub%20Actions-2088FF?style=for-the-badge&logo=githubactions&logoColor=white" />

<br/>

<h3>Team</h3>

<table>
  <tr>
    <td align="center">
      <a href="https://github.com/suuuuuuminnnnnn">
        <img src="https://avatars.githubusercontent.com/u/168920170?v=4" width="100" height="100" alt="조수민" /><br/>
        <sub><b>조수민</b></sub>
      </a>
    </td>
    <td align="center">
      <a href="https://github.com/cfcromn">
        <img src="https://avatars.githubusercontent.com/u/203099345?v=4" width="100" height="100" alt="박하민" /><br/>
        <sub><b>박하민</b></sub>
      </a>
    </td>
    <td align="center">
      <a href="https://github.com/jyx-07">
        <img src="https://avatars.githubusercontent.com/u/206808683?v=4" width="100" height="100" alt="정종윤" /><br/>
        <sub><b>정종윤</b></sub>
      </a>
    </td>
    <td align="center">
      <a href="https://github.com/chaeeun-09">
        <img src="https://avatars.githubusercontent.com/u/189111559?v=4" width="100" height="100" alt="박채은" /><br/>
        <sub><b>박채은</b></sub>
      </a>
    </td>
  </tr>
</table>

</div>
