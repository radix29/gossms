/*
    HealthClinic domains. Run after the unchanged healthclinic_database.sql,
    then healthclinic_extension.sql, healthclinic_security.sql and optionally
    healthclinic_server.sql (in master). Rerunnable; no business data is inserted.
    Security grants on these domains are in healthclinic_security.sql.
*/
SET NOCOUNT ON;
SET XACT_ABORT ON;
SET ANSI_NULLS ON;
SET QUOTED_IDENTIFIER ON;
IF DB_NAME() IN (N'master',N'model',N'msdb',N'tempdb')
    OR OBJECT_ID(N'dbo.Appointments',N'U') IS NULL
    THROW 51000,'Run in the database installed by healthclinic_database.sql.',1;
IF @@TRANCOUNT<>0 THROW 51000,'Run without an outer transaction.',1;

BEGIN TRY
    BEGIN TRANSACTION;
    IF SCHEMA_ID(N'reporting') IS NULL EXEC(N'CREATE SCHEMA reporting AUTHORIZATION dbo;');
    IF TYPE_ID(N'reporting.PhoneNumber') IS NULL
        EXEC(N'CREATE TYPE reporting.PhoneNumber FROM nvarchar(30) NULL;');
    IF OBJECT_ID(N'reporting.PhoneRule',N'R') IS NULL
        EXEC(N'CREATE RULE reporting.PhoneRule AS @value LIKE N''+%'';');
    IF OBJECT_ID(N'reporting.PhoneDefault',N'D') IS NULL
        EXEC(N'CREATE DEFAULT reporting.PhoneDefault AS N''+000'';');
    IF EXISTS (SELECT 1 FROM sys.types WHERE user_type_id=TYPE_ID(N'reporting.PhoneNumber') AND rule_object_id=0)
        EXEC sys.sp_bindrule N'reporting.PhoneRule',N'reporting.PhoneNumber';
    IF EXISTS (SELECT 1 FROM sys.types WHERE user_type_id=TYPE_ID(N'reporting.PhoneNumber') AND default_object_id=0)
        EXEC sys.sp_bindefault N'reporting.PhoneDefault',N'reporting.PhoneNumber';
    IF TYPE_ID(N'reporting.PatientIDs') IS NULL
        EXEC(N'CREATE TYPE reporting.PatientIDs AS TABLE (PatientID int NOT NULL PRIMARY KEY);');
    IF NOT EXISTS (SELECT 1 FROM sys.xml_schema_collections
                   WHERE schema_id=SCHEMA_ID(N'reporting') AND name=N'EventSchema')
        EXEC(N'CREATE XML SCHEMA COLLECTION reporting.EventSchema AS N''
            <xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
              <xs:element name="event">
                <xs:complexType mixed="true">
                  <xs:sequence>
                    <xs:any minOccurs="0" maxOccurs="unbounded" processContents="lax"/>
                  </xs:sequence>
                  <xs:anyAttribute processContents="lax"/>
                </xs:complexType>
              </xs:element>
            </xs:schema>'';');
    IF OBJECT_ID(N'reporting.AuditSequence',N'SO') IS NULL
        EXEC(N'CREATE SEQUENCE reporting.AuditSequence AS bigint START WITH 1 INCREMENT BY 1;');
    IF NOT EXISTS (SELECT 1 FROM sys.partition_functions WHERE name=N'HealthClinicAuditTime')
        EXEC(N'CREATE PARTITION FUNCTION HealthClinicAuditTime(datetime2(3))
            AS RANGE RIGHT FOR VALUES (''20260101'',''20270101'');');
    IF NOT EXISTS (SELECT 1 FROM sys.partition_schemes WHERE name=N'HealthClinicAuditTime')
        EXEC(N'CREATE PARTITION SCHEME HealthClinicAuditTime
            AS PARTITION HealthClinicAuditTime ALL TO ([PRIMARY]);');
    IF EXISTS (SELECT 1 FROM sys.objects WHERE object_id=OBJECT_ID(N'reporting.AuditSequence')
               AND ISNULL(principal_id,0)<>DATABASE_PRINCIPAL_ID(N'dbo'))
        ALTER AUTHORIZATION ON OBJECT::reporting.AuditSequence TO dbo;
    COMMIT TRANSACTION;
END TRY
BEGIN CATCH
    IF XACT_STATE()<>0 ROLLBACK TRANSACTION;
    THROW;
END CATCH;
